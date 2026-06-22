<!-- FOR AI AGENTS - Human readability is a side effect, not a goal -->
<!-- Managed by agent: keep sections and order; edit content, not structure -->
<!-- Last updated: 2026-06-22 | Last verified: 2026-06-22 -->

# AGENTS.md

**Precedence:** the **closest `AGENTS.md`** to the files you're changing wins. Root holds global defaults only.

## Project Overview

OpenAI Web Search MCP Server — exposes OpenAI's web search as an MCP `web_search` tool for any MCP client (OpenCat, Claude Desktop, etc.) with any model (DeepSeek, etc.).

- **Stack:** Go 1.26+, single dependency `github.com/mark3labs/mcp-go`
- **Protocol:** MCP 2025-11-25 Streamable HTTP, endpoint `/mcp`
- **Upstream:** OpenAI Responses API `POST /v1/responses` with `web_search` tool
- **Auth:** `Authorization: Bearer <openai-key>` header, forwarded to OpenAI
- **Model:** `X-Model` header or `--default-model` (default: `gpt-4o-mini`)

## Commands (verified)

<!-- AGENTS-GENERATED:START commands -->
| Task | Command | ~Time |
|------|---------|-------|
| Typecheck + vet | `go build ./... && go vet ./...` | ~3s |
| Format | `gofmt -w .` | ~1s |
| Build (release) | `go build -ldflags="-s -w" -o openai-search-mcp .` | ~5s |
| Test (all) | `go test -v -race -short ./...` | ~5s |
<!-- AGENTS-GENERATED:END commands -->

## Project Conventions

### Dependencies
- **Single external dependency:** `github.com/mark3labs/mcp-go` only. No other third-party packages.
- Everything else uses Go standard library (net/http, encoding/json, log/slog, etc.).
- **Always ask before adding any new dependency.**

### Internal packages
- `internal/config` — CLI flags + env vars → `Config` struct
- `internal/openai` — OpenAI Responses API client (web_search + SSE streaming)
- `internal/server` — MCP server setup, tool registration, middleware chain, custom logger

### SearchStream (Streaming)
- `openai.Client.SearchStream()` is **fully implemented** (SSE parser, buffer handling, callback API).
- It is **NOT wired into the MCP tool handler yet** — `toolHandler()` calls the synchronous `Search()`.
- **Keep the code** — do not delete it. It will be connected when streaming tool results become valuable (e.g., deep research mode).
- If asked "why isn't streaming used?", explain it's a deliberate trade-off: synchronous is simpler, sufficient for typical 2-8s searches, and avoids MCP progress-token complexity.

### Documentation
- **Two README files MUST be kept in sync:**
  - `README.md` (English)
  - `README.zh.md` (Chinese)
- Any documentation change must update both files with matching content.
- READMEs use GitHub admonitions (`> [!NOTE]`, `> [!WARNING]`), Shields.io badges, GFM tables.

### Tool Description
- `buildWebSearchTool()` in `internal/server/server.go` contains an unusually detailed tool description.
- It follows Anthropic's best practices: When to use, When NOT to use, Query tips.
- When modifying, keep the structure: **Usage triggers → Anti-patterns → Query guidance → Citation requirement**.

### Logging
- Custom `cleanHandler` slog handler in `internal/server/log.go`.
- **Noise suppression rules:**
  - `mcp.request` logs for `initialize`, `tools/list`, `tools/call` are suppressed.
  - `mcp.tool` logs are suppressed (replaced by `search ok`/`search failed`).
  - `mcp.protocol.version` and `outcome=ok` attributes are dropped.
  - `duration_s` (seconds) → `duration` with unit (µs/ms).
- **Each search produces exactly one log line** — `search ok` or `search failed`.

### Middleware Chain
Order: `rateLimitMiddleware → postOnlyMiddleware → authMiddleware → MCP handler`

| Middleware | Non-POST | No Auth | Over Limit | OK |
|-----------|----------|---------|------------|-----|
| rateLimitMiddleware | 405 | 405 | 429 | → |
| postOnlyMiddleware | 405 | → | → | → |
| authMiddleware | — | 401 | → | → |

### Error Handling
- `sanitizeError()` in server.go redacts `sk-*` patterns from error messages before logging.
- OpenAI error responses use the `openAIErrorWrapper` envelope (`{"error": {"message": "..."}}`).

### Security
- Bearer token check is **case-insensitive** (`strings.EqualFold`, RFC 7235).
- API key is **never logged**.
- Model name is validated (max 128 chars).
- Rate limiting via `--rate-limit` / `RATE_LIMIT` (token bucket, 0 = unlimited).

## Response Style
- Answer first, elaborate only if needed.
- For yes/no or status questions, lead with the answer.
- Skip preamble. Match response length to task complexity.

## Workflow
1. **Before coding**: Read this AGENTS.md + check the file you're about to edit.
2. **After each change**: Run `go build ./... && go vet ./...`.
3. **Before committing**: Run full build + vet.
4. **Before claiming done**: Show command output as evidence.

## Golden Samples (follow these patterns)
<!-- AGENTS-GENERATED:START golden-samples -->
| For | Reference | Key patterns |
|-----|-----------|--------------|
| Entrypoint | `main.go` | `config.Parse()` → `server.Run(cfg)` |
| Tool registration | `internal/server/server.go:buildWebSearchTool()` | `mcp.NewTool()` with detailed description, `WithReadOnlyHintAnnotation` |
| OpenAI API call | `internal/openai/client.go:Search()` | `POST /v1/responses`, `web_search` tool type, source extraction from annotations |
| Middleware | `internal/server/server.go:authMiddleware()` | `http.Handler` wrapper, JSON-RPC error response |
| Config | `internal/config/config.go:Parse()` | `flag.NewFlagSet` + custom `fs.Usage`, env var fallback |
| Logger | `internal/server/log.go:cleanHandler` | Custom `slog.Handler`, noise suppression, duration conversion |
<!-- AGENTS-GENERATED:END golden-samples -->

## Heuristics (quick decisions)
<!-- AGENTS-GENERATED:START heuristics -->
| When | Do |
|------|-----|
| Adding package | Internal → `internal/`, no public packages |
| Adding dependency | Ask first — single-dependency policy |
| Updating README | Update BOTH `README.md` AND `README.zh.md` |
| Modifying tool description | Follow structure: triggers → anti-patterns → tips → citation |
| Adding log output | Ensure it doesn't break "one line per search" contract |
| Unsure about pattern | Check Golden Samples above |
<!-- AGENTS-GENERATED:END heuristics -->

## Module Boundaries
> Source: go-conventions

### Internal Packages (compiler-enforced)
- `internal/config` — configuration parsing (CLI + env)
- `internal/server` — MCP server, middleware, tool handler, logger
- `internal/openai` — OpenAI API client (responses endpoint, SSE streaming parser)

## When instructions conflict
The nearest `AGENTS.md` wins. Explicit user prompts override files.
- For Go-specific patterns, defer to language idioms and standard library conventions.
- Documentation always updates both `README.md` and `README.zh.md` in lockstep.

