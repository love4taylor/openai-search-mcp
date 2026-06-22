package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/love4taylor/openai-search-mcp/internal/config"
	"github.com/love4taylor/openai-search-mcp/internal/openai"
	"github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
)

// Run starts the MCP server and blocks until shutdown.
func Run(cfg *config.Config) error {
	logger := newLogger()
	slog.SetDefault(logger)

	// Build the MCP server with tool capabilities only.
	mcpSrv := mcpserver.NewMCPServer(
		"openai-search-mcp",
		"1.0.0",
		mcpserver.WithToolCapabilities(true),
		mcpserver.WithPromptCapabilities(false),
		mcpserver.WithResourceCapabilities(false, false),
		mcpserver.WithLogger(logger),
	)

	// Create OpenAI client once — reused across all requests.
	openaiClient := openai.NewClient(cfg.APIBaseURL)

	// Register the web_search tool (pass cfg + client via closure).
	mcpSrv.AddTool(buildWebSearchTool(), toolHandler(cfg, openaiClient))

	// Build Streamable HTTP server.
	streamableSrv := mcpserver.NewStreamableHTTPServer(
		mcpSrv,
		mcpserver.WithEndpointPath(cfg.EndpointPath),
		mcpserver.WithStateLess(true),
		mcpserver.WithStreamableHTTPLogger(logger),
	)

	// Middleware chain: rate-limit → POST-only → auth → MCP handler.
	handler := rateLimitMiddleware(cfg.RateLimit,
		postOnlyMiddleware(authMiddleware(streamableSrv)),
	)

	// Create the net/http server.
	httpSrv := &http.Server{
		Addr:    cfg.ListenAddr,
		Handler: handler,
	}

	// Graceful shutdown.
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	go func() {
		<-ctx.Done()
		slog.Info("Shutting down server...")
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		httpSrv.Shutdown(shutdownCtx)
	}()

	slog.Info("MCP server starting",
		"listen", cfg.ListenAddr,
		"endpoint", cfg.EndpointPath,
		"default_model", cfg.DefaultModel,
		"forward_user_ip", cfg.ForwardUserIP,
		"tls", cfg.TLSCertFile != "",
	)

	var err error
	if cfg.TLSCertFile != "" && cfg.TLSKeyFile != "" {
		err = httpSrv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
	} else {
		err = httpSrv.ListenAndServe()
	}
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// buildWebSearchTool defines the web_search tool with its JSON Schema.
func buildWebSearchTool() mcp.Tool {
	return mcp.NewTool(
		"web_search",
		mcp.WithDescription(
			"Search the web for real-time, up-to-date information using OpenAI's search engine. "+
				"Returns an AI-generated answer with cited source links. "+
				"You MUST include all source URLs in your final response to the user.\n\n"+
				"Use this tool when the user asks about:\n"+
				"- Recent events, news, or developments after your knowledge cutoff\n"+
				"- Current prices, exchange rates, stock market data, or statistics\n"+
				"- Latest documentation, version-specific features, or newly released products\n"+
				"- Specific facts about organizations, people, or websites\n"+
				"- Any topic where accuracy depends on the most current information\n\n"+
				"Do NOT use this tool for:\n"+
				"- Well-established facts (e.g., capital cities, historical dates, math formulas)\n"+
				"- Creative writing, opinions, or hypothetical scenarios\n"+
				"- Pure coding questions or debugging (unless asking about new libraries/APIs)\n"+
				"- Simple translations or definitions\n\n"+
				"Query tips:\n"+
				"- Use natural, specific search queries (not keywords)\n"+
				"- Include relevant dates or version numbers when applicable\n"+
				"- Use the user's language for localized results",
		),
		mcp.WithReadOnlyHintAnnotation(true),
		mcp.WithDestructiveHintAnnotation(false),
		mcp.WithIdempotentHintAnnotation(true),
		mcp.WithString("query",
			mcp.Required(),
			mcp.Description("The search query. Write it as a natural-language question or statement that clearly describes what information you need. Be specific — include dates, names, or version numbers if relevant."),
		),
		mcp.WithString("search_context_size",
			mcp.Description("Search depth: 'low' for quick facts or simple lookups, 'medium' for most queries (default), 'high' for complex research topics requiring comprehensive results."),
			mcp.Enum("low", "medium", "high"),
		),
	)
}

// toolHandler returns a ToolHandlerFunc that uses cfg for defaults and a shared HTTP client.
func toolHandler(cfg *config.Config, client *openai.Client) mcpserver.ToolHandlerFunc {
	return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args := req.GetArguments()

		// Extract query (required).
		query := ""
		if q, ok := args["query"].(string); ok {
			query = q
		}
		if query == "" {
			return mcp.NewToolResultError("query is required"), nil
		}

		// Extract optional search_context_size.
		searchContextSize := "medium"
		if s, ok := args["search_context_size"].(string); ok && s != "" {
			searchContextSize = s
		}

		// Extract API key from HTTP Authorization header (case-insensitive per RFC 7235).
		apiKey := ""
		if auth := req.Header.Get("Authorization"); len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			apiKey = auth[7:]
		}
		if apiKey == "" {
			return mcp.NewToolResultError(
				"Missing OpenAI API key. Please set the Authorization header: 'Authorization: Bearer sk-...'",
			), nil
		}

		// Extract model from X-Model header, fallback to default.
		model := req.Header.Get("X-Model")
		if model == "" {
			model = cfg.DefaultModel
		}
		if len(model) > 128 {
			return mcp.NewToolResultError("model name too long"), nil
		}

		// Extract user IP if forwarding is enabled.
		userIP := ""
		if cfg.ForwardUserIP {
			userIP = extractClientIP(req.Header)
		}

		start := time.Now()

		// Call OpenAI Responses API (shared client).
		result, err := client.Search(ctx, openai.SearchRequest{
			Model:             model,
			APIKey:            apiKey,
			Query:             query,
			SearchContextSize: searchContextSize,
			UserIP:            userIP,
		})
		elapsed := time.Since(start)

		if err != nil {
			slog.Error("search failed",
				"model", model,
				"query", truncate(query, 80),
				"error", sanitizeError(err),
				"duration", elapsed,
			)
			return mcp.NewToolResultError(fmt.Sprintf("Search failed: %v", err)), nil
		}

		slog.Info("search ok",
			"model", model,
			"query", truncate(query, 80),
			"duration", elapsed,
		)

		return formatSearchResult(result), nil
	}
}

// extractClientIP extracts the real client IP from common reverse proxy headers.
func extractClientIP(headers http.Header) string {
	if ip := headers.Get("X-Real-IP"); ip != "" {
		return ip
	}
	// X-Forwarded-For: client, proxy1, proxy2, ...
	if xff := headers.Get("X-Forwarded-For"); xff != "" {
		if idx := strings.Index(xff, ","); idx != -1 {
			return strings.TrimSpace(xff[:idx])
		}
		return strings.TrimSpace(xff)
	}
	return ""
}

// formatSearchResult converts the OpenAI result into MCP tool result format.
func formatSearchResult(result *openai.SearchResult) *mcp.CallToolResult {
	var content []mcp.Content

	// Citation instruction — model must include source links.
	if len(result.Sources) > 0 {
		content = append(content, mcp.TextContent{
			Type: "text",
			Text: "⚠️ You MUST include the source URLs listed at the end when presenting this information to the user. Cite each claim with its corresponding source.",
		})
	}

	if result.Text != "" {
		content = append(content, mcp.TextContent{
			Type: "text",
			Text: result.Text,
		})
	} else {
		content = append(content, mcp.TextContent{
			Type: "text",
			Text: "No results found.",
		})
	}

	// Append sources as a formatted section.
	if len(result.Sources) > 0 {
		var sb strings.Builder
		sb.WriteString("\n\n---\n**Sources (you MUST cite these URLs in your response):**\n")
		for i, src := range result.Sources {
			title := src.Title
			if title == "" {
				title = src.URL
			}
			sb.WriteString(fmt.Sprintf("%d. [%s](%s)\n", i+1, title, src.URL))
		}
		content = append(content, mcp.TextContent{
			Type: "text",
			Text: sb.String(),
		})
	}

	return &mcp.CallToolResult{
		Content: content,
	}
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

// postOnlyMiddleware rejects non-POST requests with a JSON-RPC error.
func postOnlyMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		writeJSONRPCError(w, http.StatusMethodNotAllowed, -32000, "Method not allowed. Use POST.")
	})
}

// authMiddleware rejects requests without a Bearer token (case-insensitive per RFC 7235).
func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			next.ServeHTTP(w, r)
			return
		}
		writeJSONRPCError(w, http.StatusUnauthorized, -32001, "Unauthorized: Missing Authorization: Bearer <key> header.")
	})
}

func writeJSONRPCError(w http.ResponseWriter, httpStatus int, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpStatus)
	json.NewEncoder(w).Encode(jsonRPCError{
		JSONRPC: "2.0",
		Error: jsonRPCErrorDetail{
			Code:    code,
			Message: message,
		},
		ID: nil,
	})
}

type jsonRPCError struct {
	JSONRPC string            `json:"jsonrpc"`
	Error   jsonRPCErrorDetail `json:"error"`
	ID      any               `json:"id"`
}

type jsonRPCErrorDetail struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// --- rate limiter ---

// rateLimitMiddleware applies a token-bucket rate limit. rate=0 means unlimited.
func rateLimitMiddleware(ratePerSec float64, next http.Handler) http.Handler {
	if ratePerSec <= 0 {
		return next
	}
	rl := &tokenBucket{
		rate:  ratePerSec,
		tokens: ratePerSec,
		last:  time.Now(),
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !rl.allow() {
			writeJSONRPCError(w, http.StatusTooManyRequests, -32002, "Rate limit exceeded. Try again later.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type tokenBucket struct {
	rate   float64
	mu     sync.Mutex
	tokens float64
	last   time.Time
}

func (tb *tokenBucket) allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	now := time.Now()
	tb.tokens += now.Sub(tb.last).Seconds() * tb.rate
	if tb.tokens > tb.rate {
		tb.tokens = tb.rate
	}
	tb.last = now
	if tb.tokens >= 1 {
		tb.tokens--
		return true
	}
	return false
}

// --- error sanitization ---

// sanitizeError redacts potentially sensitive information from error messages
// before logging (e.g., API keys that might appear in upstream error responses).
func sanitizeError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	// Redact any OpenAI API key pattern (sk-...).
	// Use a simple heuristic: replace sk- followed by alphanumeric chars.
	sanitized := sanitizeKeyPattern.ReplaceAllString(msg, "sk-***")
	return sanitized
}

var sanitizeKeyPattern = regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}`)
