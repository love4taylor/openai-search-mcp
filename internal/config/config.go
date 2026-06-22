package config

import (
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
)

// Config holds all configuration for the MCP server.
type Config struct {
	ListenAddr    string
	TLSCertFile   string
	TLSKeyFile    string
	DefaultModel  string
	APIBaseURL    string
	EndpointPath  string
	ForwardUserIP bool
	RateLimit     float64 // requests per second, 0 = unlimited
}

// Parse reads configuration from CLI flags and environment variables.
func Parse() *Config {
	cfg := &Config{}

	fs := flag.NewFlagSet(os.Args[0], flag.ExitOnError)

	fs.StringVar(&cfg.ListenAddr, "listen", envOrDefault("LISTEN_ADDR", ":8080"), "HTTP listen address")
	fs.StringVar(&cfg.TLSCertFile, "tls-cert", envOrDefault("TLS_CERT", ""), "TLS certificate path")
	fs.StringVar(&cfg.TLSKeyFile, "tls-key", envOrDefault("TLS_KEY", ""), "TLS key path")
	fs.StringVar(&cfg.DefaultModel, "default-model", envOrDefault("DEFAULT_MODEL", "gpt-4o-mini"), "Default OpenAI model")
	fs.StringVar(&cfg.APIBaseURL, "api-base", envOrDefault("OPENAI_API_BASE", "https://api.openai.com/v1"), "OpenAI API base URL")
	fs.StringVar(&cfg.EndpointPath, "endpoint", envOrDefault("MCP_ENDPOINT", "/mcp"), "MCP endpoint path")

	forwardDefault := "true"
	if v := os.Getenv("FORWARD_USER_IP"); v != "" {
		forwardDefault = v
	}
	fs.BoolVar(&cfg.ForwardUserIP, "forward-user-ip", forwardDefault == "true", "Forward client IP to OpenAI")

	rateLimitDefault := 0.0
	if v := os.Getenv("RATE_LIMIT"); v != "" {
		if parsed, err := strconv.ParseFloat(v, 64); err == nil {
			rateLimitDefault = parsed
		}
	}
	fs.Float64Var(&cfg.RateLimit, "rate-limit", rateLimitDefault, "Max requests per second (0 = unlimited)")

	// Custom usage with --gnu style.
	fs.Usage = func() {
		w := tabwriter.NewWriter(os.Stderr, 0, 0, 2, ' ', 0)

		fmt.Fprintf(os.Stderr, "\n  openai-search-mcp — OpenAI Web Search MCP Server\n\n")
		fmt.Fprintf(os.Stderr, "  Usage:\n    %s [options]\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  Options:\n")

		fs.VisitAll(func(f *flag.Flag) {
			name := "--" + f.Name
			if f.Name == "forward-user-ip" || f.Name == "rate-limit" {
				fmt.Fprintf(w, "    %s\t%s\t(env: %s)\n", name, f.Usage, envName(f.Name))
			} else if f.DefValue == "" {
				fmt.Fprintf(w, "    %s <value>\t%s\t(env: %s)\n", name, f.Usage, envName(f.Name))
			} else {
				fmt.Fprintf(w, "    %s <value>\t%s\t(default: %s, env: %s)\n", name, f.Usage, f.DefValue, envName(f.Name))
			}
		})

		w.Flush()

		fmt.Fprintf(os.Stderr, "\n  Examples:\n")
		fmt.Fprintf(os.Stderr, "    %s --listen :9090 --default-model gpt-4o\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "    %s --forward-user-ip=false --rate-limit 10\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "    %s --tls-cert cert.pem --tls-key key.pem\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "\n  Client headers (set by your MCP client):\n")
		fmt.Fprintf(os.Stderr, "    Authorization: Bearer <openai-api-key>    (required)\n")
		fmt.Fprintf(os.Stderr, "    X-Model: <model>                          (optional, default from --default-model)\n")
		fmt.Fprintf(os.Stderr, "\n")
	}

	fs.Parse(os.Args[1:])
	return cfg
}

// flagEnvMap maps flag names to their environment variable names.
var flagEnvMap = map[string]string{
	"listen":          "LISTEN_ADDR",
	"tls-cert":        "TLS_CERT",
	"tls-key":         "TLS_KEY",
	"default-model":   "DEFAULT_MODEL",
	"api-base":        "OPENAI_API_BASE",
	"endpoint":        "MCP_ENDPOINT",
	"forward-user-ip": "FORWARD_USER_IP",
	"rate-limit":      "RATE_LIMIT",
}

func envName(flagName string) string {
	if name, ok := flagEnvMap[flagName]; ok {
		return name
	}
	return strings.ReplaceAll(strings.ToUpper(flagName), "-", "_")
}

func envOrDefault(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}
