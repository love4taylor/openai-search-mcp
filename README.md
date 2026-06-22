<div align="center">

# openai-search-mcp

**OpenAI Web Search as an MCP tool — for any client, any model.**

[![Go Version](https://img.shields.io/github/go-mod/go-version/love4taylor/openai-search-mcp)](https://go.dev/)
[![License](https://img.shields.io/github/license/love4taylor/openai-search-mcp)](LICENSE)
[![MCP Protocol](https://img.shields.io/badge/MCP-2025--11--25-blue)](https://modelcontextprotocol.io/)

[English](README.md) | [中文](README.zh.md)

</div>

A lightweight [MCP](https://modelcontextprotocol.io/) server that wraps OpenAI's web search capability into a single `web_search` tool. Use it to give any MCP-compatible client — and any model — real-time internet access.

## Why?

You use [OpenCat](https://opencat.app/), [Claude Desktop](https://claude.ai/download), or another MCP client with a model like **DeepSeek V4** that doesn't support web search natively. Add this server and the model can search the web through OpenAI — automatically.

```
┌──────────────┐       MCP Streamable HTTP       ┌──────────────────┐       HTTPS        ┌──────────────┐
│  OpenCat /   │ ◄──────────────────────────────► │  openai-search-  │ ◄────────────────► │  OpenAI API  │
│  Claude      │     POST /mcp                    │  mcp             │   /v1/responses   │              │
│  (any model) │                                   │  (Go)            │                    │              │
└──────────────┘                                   └──────────────────┘                    └──────────────┘
```

## Quick Start

```bash
# Install
go install github.com/love4taylor/openai-search-mcp@latest

# Run
openai-search-mcp --listen :8080 --default-model gpt-4o-mini
```

### OpenCat Configuration

```json
{
  "mcpServers": {
    "openai-search": {
      "type": "streamableHttp",
      "url": "http://localhost:8080/mcp",
      "headers": {
        "Authorization": "Bearer sk-your-openai-api-key",
        "X-Model": "gpt-4o-mini"
      }
    }
  }
}
```

### Claude Desktop Configuration

```json
{
  "mcpServers": {
    "openai-search": {
      "command": "openai-search-mcp",
      "args": ["--listen", "127.0.0.1:0"],
      "env": {
        "DEFAULT_MODEL": "gpt-4o-mini"
      },
      "headers": {
        "Authorization": "Bearer sk-your-openai-api-key"
      }
    }
  }
}
```

## Features

- **Single `web_search` tool** — returns AI-generated answers with source URLs
- **Streamable HTTP transport** — MCP 2025-11-25 protocol, one `/mcp` endpoint
- **Per-request auth & model** — API key via `Authorization` header, model via `X-Model` header
- **Privacy toggle** — `--forward-user-ip=false` hides client IP from OpenAI
- **TLS ready** — built-in certificate support, or run behind nginx
- **Proxy friendly** — custom API base URL for relays and gateways
- **Rate limiting** — configurable token bucket (`--rate-limit`), returns 429 on overflow
- **Clean logging** — structured, noise-suppressed, human-readable log output

## Configuration

### Server Flags

| Flag | Env Variable | Default | Description |
|------|-------------|---------|-------------|
| `--listen` | `LISTEN_ADDR` | `:8080` | HTTP listen address |
| `--tls-cert` | `TLS_CERT` | — | TLS certificate path |
| `--tls-key` | `TLS_KEY` | — | TLS private key path |
| `--default-model` | `DEFAULT_MODEL` | `gpt-4o-mini` | Default model when client omits `X-Model` |
| `--api-base` | `OPENAI_API_BASE` | `https://api.openai.com/v1` | OpenAI-compatible API base URL |
| `--endpoint` | `MCP_ENDPOINT` | `/mcp` | MCP endpoint path |
| `--forward-user-ip` | `FORWARD_USER_IP` | `true` | Forward client IP to OpenAI |
| `--rate-limit` | `RATE_LIMIT` | `0` (unlimited) | Max requests per second |

### Client HTTP Headers

| Header | Required | Purpose |
|--------|----------|---------|
| `Authorization: Bearer <key>` | Yes | OpenAI API key |
| `X-Model: <model>` | No | Per-request model override |

> [!NOTE]
> Without `Authorization: Bearer`, the server returns `401` with a JSON-RPC error. Non-POST requests return `405`.

## The `web_search` Tool

| Parameter | Type | Required | Values | Description |
|-----------|------|----------|--------|-------------|
| `query` | string | Yes | — | Natural-language search query |
| `search_context_size` | string | No | `low`, `medium`, `high` | Search depth (default: `medium`) |

The tool description guides the calling model on **when to search**, **when not to**, and **how to craft effective queries** — reducing unnecessary calls and improving results.

## Privacy

`--forward-user-ip` controls whether the client's real IP is forwarded to OpenAI for location-aware results:

```bash
# Forward client IP (default) — better local results
openai-search-mcp

# Hide client IP — OpenAI sees only the server IP
openai-search-mcp --forward-user-ip=false
```

When enabled, the server reads `X-Real-IP` or `X-Forwarded-For` headers set by your reverse proxy.

## Behind nginx

```nginx
server {
    listen 443 ssl;
    server_name mcp.example.com;

    ssl_certificate     /etc/ssl/certs/example.com.pem;
    ssl_certificate_key /etc/ssl/private/example.com.key;

    location /mcp {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        # Required for SSE streaming
        proxy_set_header Connection '';
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 300s;

        # Forward client IP
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header Host $host;
    }
}
```

## Supported Models

All models that support the Responses API with tool calling work with `web_search`. The following have been verified:

| Model | Notes |
|-------|-------|
| `gpt-4o-mini` | Default — best value for most queries |
| `gpt-4o` | General-purpose, full capability |
| `gpt-4.1` / `gpt-4.1-mini` | 1M context window |
| `gpt-5.4` / `gpt-5.4-mini` / `gpt-5.4-pro` | Fast, cost-efficient, full tool support |
| `gpt-5.5` / `gpt-5.5-pro` | Recommended for complex multi-step search |
| `gpt-5` | Requires reasoning effort above `minimal` |
| `o3-deep-research` / `o4-mini-deep-research` | Deep research variants with extended search |

> [!WARNING]
> **Nano variants** (`gpt-4.1-nano`, `gpt-5.4-nano`) do **not** support tool calling and cannot be used with `web_search`.
>
> **Base reasoning models** (`o3`, `o3-pro`, `o4-mini`) do not support `web_search` — use the `-deep-research` variants instead.
>
> **Legacy preview models** (`gpt-4o-search-preview`, `gpt-4o-mini-search-preview`) are deprecated and will be shut down **2026-07-23**.

## Development

```bash
git clone https://github.com/love4taylor/openai-search-mcp.git
cd openai-search-mcp
go build -ldflags="-s -w" -o openai-search-mcp .
```

## License

MIT
