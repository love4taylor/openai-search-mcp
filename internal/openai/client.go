package openai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client calls the OpenAI Responses API with web_search tool enabled.
type Client struct {
	baseURL    string
	httpClient *http.Client
}

// NewClient creates a new OpenAI API client.
func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

// SearchRequest holds parameters for a web search call.
type SearchRequest struct {
	Model             string
	APIKey            string
	Query             string
	SearchContextSize string // "low", "medium", "high"
	UserIP            string // optional, for location-based results
	Stream            bool
}

// SearchResult holds the final result of a web search.
type SearchResult struct {
	Text    string   // the answer text from the model
	Sources []Source // URLs consulted during search
}

// Source represents a web source consulted by the search.
type Source struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
}

// SearchStreamCallback is called for each chunk of streaming output.
// Returns the delta text. If done is true, this is the final callback with the full result.
type SearchStreamCallback func(delta string, done bool, result *SearchResult) error

// --- request/response types for the Responses API ---

type responsesRequest struct {
	Model      string              `json:"model"`
	Input      string              `json:"input"`
	Tools      []responsesTool     `json:"tools"`
	ToolChoice string              `json:"tool_choice,omitempty"`
	Stream     bool                `json:"stream,omitempty"`
	Include    []string            `json:"include,omitempty"`
	User       string              `json:"user,omitempty"`
}

type responsesTool struct {
	Type              string            `json:"type"`
	SearchContextSize string            `json:"search_context_size,omitempty"`
	UserLocation      *userLocation     `json:"user_location,omitempty"`
}

type userLocation struct {
	IPAddress string `json:"ip_address,omitempty"`
}

// Search performs a web search via the OpenAI Responses API (non-streaming).
func (c *Client) Search(ctx context.Context, req SearchRequest) (*SearchResult, error) {
	body := responsesRequest{
		Model: req.Model,
		Input: req.Query,
		Tools: []responsesTool{
			{
				Type:              "web_search",
				SearchContextSize: req.SearchContextSize,
				UserLocation:      buildUserLocation(req.UserIP),
			},
		},
		ToolChoice: "auto",
		Include:    []string{"web_search_call.action.sources"},
	}

	resp, err := c.doRequest(ctx, req.APIKey, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, parseError(resp)
	}

	var rr responsesResponse
	if err := json.NewDecoder(resp.Body).Decode(&rr); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return extractResult(&rr)
}

// SearchStream performs a web search with streaming, calling cb for each text delta.
func (c *Client) SearchStream(ctx context.Context, req SearchRequest, cb SearchStreamCallback) error {
	body := responsesRequest{
		Model: req.Model,
		Input: req.Query,
		Tools: []responsesTool{
			{
				Type:              "web_search",
				SearchContextSize: req.SearchContextSize,
				UserLocation:      buildUserLocation(req.UserIP),
			},
		},
		ToolChoice: "auto",
		Stream:     true,
		Include:    []string{"web_search_call.action.sources"},
	}

	resp, err := c.doRequest(ctx, req.APIKey, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return parseError(resp)
	}

	return c.parseSSEStream(ctx, resp.Body, cb)
}

func (c *Client) doRequest(ctx context.Context, apiKey string, body responsesRequest) (*http.Response, error) {
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/responses", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	if body.Stream {
		httpReq.Header.Set("Accept", "text/event-stream")
	}

	return c.httpClient.Do(httpReq)
}

// --- SSE streaming ---

func (c *Client) parseSSEStream(ctx context.Context, body io.Reader, cb SearchStreamCallback) error {
	scanner := bufio.NewScanner(body)
	// Increase buffer for potentially large lines
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	var (
		textBuf    strings.Builder
		finalText  string
		sources    []Source
	)

	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}

		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")

			if data == "[DONE]" {
				continue
			}

			var evt sseEvent
			if err := json.Unmarshal([]byte(data), &evt); err != nil {
				continue
			}

			switch evt.Type {
			case "response.output_text.delta":
				textBuf.WriteString(evt.Delta)
				_ = cb(evt.Delta, false, nil)

			case "response.completed":
				rr := evt.Response
				if rr != nil {
					result, _ := extractResult(rr)
					if result != nil {
						finalText = result.Text
						sources = result.Sources
					}
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read SSE stream: %w", err)
	}

	// If no completed event, use accumulated text
	if finalText == "" {
		finalText = textBuf.String()
	}

	return cb("", true, &SearchResult{Text: finalText, Sources: sources})
}

// --- response types ---

type responsesResponse struct {
	ID      string           `json:"id"`
	Status  string           `json:"status"`
	Output  []outputItem     `json:"output"`
	Usage   *usageInfo       `json:"usage,omitempty"`
	Error   *apiError        `json:"error,omitempty"`
}

type outputItem struct {
	Type          string           `json:"type"`
	Content       []contentPart    `json:"content,omitempty"`
	WebSearchCall *webSearchCall   `json:"web_search_call,omitempty"`
}

	type contentPart struct {
		Type        string          `json:"type"`
		Text        string          `json:"text,omitempty"`
		Annotations []annotation    `json:"annotations,omitempty"`
		Output      []outputItem    `json:"output,omitempty"`
		Provider    *providerInfo   `json:"provider,omitempty"`
	}

	type annotation struct {
		Type       string `json:"type"` // "url_citation"
		URL        string `json:"url,omitempty"`
		Title      string `json:"title,omitempty"`
		StartIndex int    `json:"start_index,omitempty"`
		EndIndex   int    `json:"end_index,omitempty"`
	}

type providerInfo struct {
	Name string `json:"name"`
}

type webSearchCall struct {
	ID      string          `json:"id"`
	Status  string          `json:"status"`
	Action  *webSearchAction `json:"action,omitempty"`
}

	type webSearchAction struct {
		Type    string       `json:"type,omitempty"` // "search", "open_page", "find_in_page"
		Query   string       `json:"query,omitempty"`
		Sources []sourceItem `json:"sources,omitempty"`
	}

type sourceItem struct {
	URL    string `json:"url"`
	Title  string `json:"title,omitempty"`
	Domain string `json:"domain,omitempty"`
}

type usageInfo struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

type apiError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
	Code    string `json:"code,omitempty"`
}

// openAIErrorWrapper matches OpenAI's error response envelope.
type openAIErrorWrapper struct {
	Error apiError `json:"error"`
}

// --- SSE event types ---

type sseEvent struct {
	Type     string             `json:"type"`
	Delta    string             `json:"delta,omitempty"`
	Response *responsesResponse `json:"response,omitempty"`
}

// --- helpers ---

func buildUserLocation(ip string) *userLocation {
	if ip == "" {
		return nil
	}
	return &userLocation{IPAddress: ip}
}

func extractResult(rr *responsesResponse) (*SearchResult, error) {
	if rr.Error != nil {
		return nil, fmt.Errorf("openai api error: %s (type=%s)", rr.Error.Message, rr.Error.Type)
	}

	var textParts []string
	var sources []Source
	seen := make(map[string]bool) // deduplicate URLs

	for _, item := range rr.Output {
		switch item.Type {
		case "message":
			for _, part := range item.Content {
				if part.Type == "output_text" && part.Text != "" {
					textParts = append(textParts, part.Text)
				}
				// Extract url_citation annotations.
				for _, ann := range part.Annotations {
					if ann.Type == "url_citation" && ann.URL != "" && !seen[ann.URL] {
						seen[ann.URL] = true
						sources = append(sources, Source{URL: ann.URL, Title: ann.Title})
					}
				}
			}
		case "web_search_call":
			if item.WebSearchCall != nil && item.WebSearchCall.Action != nil {
				for _, s := range item.WebSearchCall.Action.Sources {
					if s.URL != "" && !seen[s.URL] {
						seen[s.URL] = true
						sources = append(sources, Source{URL: s.URL, Title: s.Title})
					}
				}
			}
		}
	}

	return &SearchResult{
		Text:    strings.Join(textParts, "\n\n"),
		Sources: sources,
	}, nil
}

func parseError(resp *http.Response) error {
	body, _ := io.ReadAll(resp.Body)
	var wrapper openAIErrorWrapper
	if json.Unmarshal(body, &wrapper) == nil && wrapper.Error.Message != "" {
		return fmt.Errorf("openai http %d: %s", resp.StatusCode, wrapper.Error.Message)
	}
	return fmt.Errorf("openai http %d: %s", resp.StatusCode, string(body))
}
