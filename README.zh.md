<div align="center">

# openai-search-mcp

**将 OpenAI 网页搜索封装为 MCP 工具 — 任意客户端、任意模型皆可用。**

[![Go Version](https://img.shields.io/github/go-mod/go-version/love4taylor/openai-search-mcp)](https://go.dev/)
[![License](https://img.shields.io/github/license/love4taylor/openai-search-mcp)](LICENSE)
[![MCP Protocol](https://img.shields.io/badge/MCP-2025--11--25-blue)](https://modelcontextprotocol.io/)

[English](README.md) | [中文](README.zh.md)

</div>

一个轻量 [MCP](https://modelcontextprotocol.io/) 服务器，将 OpenAI 的网页搜索能力封装为 `web_search` 工具。可为任意 MCP 客户端和模型提供实时互联网搜索。

## 解决什么问题？

你使用 [OpenCat](https://opencat.app/)、[Claude Desktop](https://claude.ai/download) 等 MCP 客户端，搭配 **DeepSeek V4** 等不支持原生网页搜索的模型。接入本服务后，模型即可通过 OpenAI 自动搜索互联网。

```
┌──────────────┐       MCP Streamable HTTP       ┌──────────────────┐       HTTPS        ┌──────────────┐
│  OpenCat /   │ ◄──────────────────────────────► │  openai-search-  │ ◄────────────────► │  OpenAI API  │
│  Claude      │     POST /mcp                    │  mcp             │   /v1/responses   │              │
│  (任意模型)   │                                   │  (Go)            │                    │              │
└──────────────┘                                   └──────────────────┘                    └──────────────┘
```

## 快速开始

```bash
# 安装
go install github.com/love4taylor/openai-search-mcp@latest

# 启动
openai-search-mcp --listen :8080 --default-model gpt-4o-mini
```

### OpenCat 配置

```json
{
  "mcpServers": {
    "openai-search": {
      "type": "streamableHttp",
      "url": "http://localhost:8080/mcp",
      "headers": {
        "Authorization": "Bearer sk-你的-openai-api-key",
        "X-Model": "gpt-4o-mini"
      }
    }
  }
}
```

### Claude Desktop 配置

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
        "Authorization": "Bearer sk-你的-openai-api-key"
      }
    }
  }
}
```

## 特性

- **`web_search` 工具** — 返回 AI 生成的答案及来源链接
- **Streamable HTTP 传输** — MCP 2025-11-25 协议，单一 `/mcp` 端点
- **按请求鉴权与选模型** — API Key 通过 `Authorization` 头、模型通过 `X-Model` 头指定
- **隐私开关** — `--forward-user-ip=false` 可向 OpenAI 隐藏客户端 IP
- **TLS 支持** — 内置证书支持，也可置于 nginx 之后
- **代理兼容** — 自定义 API 地址，适配中转和网关
- **速率限制** — 可配置令牌桶（`--rate-limit`），超限返回 429
- **清爽日志** — 结构化输出，自动屏蔽握手噪音，人类友好

## 配置说明

### 服务器参数

| 参数 | 环境变量 | 默认值 | 说明 |
|------|---------|--------|------|
| `--listen` | `LISTEN_ADDR` | `:8080` | HTTP 监听地址 |
| `--tls-cert` | `TLS_CERT` | — | TLS 证书路径 |
| `--tls-key` | `TLS_KEY` | — | TLS 私钥路径 |
| `--default-model` | `DEFAULT_MODEL` | `gpt-4o-mini` | 客户端未指定模型时的默认值 |
| `--api-base` | `OPENAI_API_BASE` | `https://api.openai.com/v1` | OpenAI 兼容 API 地址 |
| `--endpoint` | `MCP_ENDPOINT` | `/mcp` | MCP 端点路径 |
| `--forward-user-ip` | `FORWARD_USER_IP` | `true` | 是否向 OpenAI 转发客户端 IP |
| `--rate-limit` | `RATE_LIMIT` | `0`（无限制） | 每秒最大请求数 |

### 客户端 HTTP 头

| Header | 必填 | 用途 |
|--------|------|------|
| `Authorization: Bearer <key>` | 是 | OpenAI API Key |
| `X-Model: <model>` | 否 | 按请求覆盖模型 |

> [!NOTE]
> 未携带 `Authorization: Bearer` 的请求返回 `401`（JSON-RPC 错误格式）。非 POST 请求返回 `405`。

## `web_search` 工具

| 参数 | 类型 | 必填 | 可选值 | 说明 |
|------|------|------|--------|------|
| `query` | string | 是 | — | 自然语言搜索查询 |
| `search_context_size` | string | 否 | `low`, `medium`, `high` | 搜索深度（默认 `medium`） |

工具描述中包含了详细的**何时搜索**、**何时不搜**和**查询技巧**——帮助调用方模型做出更准确的判断，减少无效调用。

## 隐私

`--forward-user-ip` 控制是否将客户端真实 IP 转发给 OpenAI 以获取地理位置相关的搜索结果：

```bash
# 转发客户端 IP（默认）— 获取更精准的本地化结果
openai-search-mcp

# 隐藏客户端 IP — OpenAI 仅能看见服务器 IP
openai-search-mcp --forward-user-ip=false
```

开启时，服务端读取反向代理注入的 `X-Real-IP` 或 `X-Forwarded-For` 头。

## nginx 反向代理

```nginx
server {
    listen 443 ssl;
    server_name mcp.example.com;

    ssl_certificate     /etc/ssl/certs/example.com.pem;
    ssl_certificate_key /etc/ssl/private/example.com.key;

    location /mcp {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;

        # SSE 流式传输必须
        proxy_set_header Connection '';
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 300s;

        # 传递客户端 IP
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header Host $host;
    }
}
```

## 支持的模型

所有支持 Responses API 工具调用的模型均可使用 `web_search`。以下已经过验证：

| 模型 | 说明 |
|------|------|
| `gpt-4o-mini` | 默认 — 大多数查询性价比最高 |
| `gpt-4o` | 通用，完整能力 |
| `gpt-4.1` / `gpt-4.1-mini` | 100 万 token 上下文 |
| `gpt-5.4` / `gpt-5.4-mini` / `gpt-5.4-pro` | 快速、低成本，完整工具支持 |
| `gpt-5.5` / `gpt-5.5-pro` | 推荐用于复杂的多步搜索 |
| `gpt-5` | 需推理努力度高于 `minimal` |
| `o3-deep-research` / `o4-mini-deep-research` | 深度搜索变体，支持扩展研究 |

> [!WARNING]
> **Nano 变体**（`gpt-4.1-nano`、`gpt-5.4-nano`）**不**支持工具调用，无法用于 `web_search`。
>
> **基础推理模型**（`o3`、`o3-pro`、`o4-mini`）不支持 `web_search` — 请使用 `-deep-research` 变体。
>
> **旧版预览模型**（`gpt-4o-search-preview`、`gpt-4o-mini-search-preview`）已弃用，将于 **2026-07-23** 关闭。

## 开发

```bash
git clone https://github.com/love4taylor/openai-search-mcp.git
cd openai-search-mcp
go build -ldflags="-s -w" -o openai-search-mcp .
```

## License

MIT
