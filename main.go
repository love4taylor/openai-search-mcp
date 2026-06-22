package main

import (
	"fmt"
	"os"

	"github.com/love4taylor/openai-search-mcp/internal/config"
	"github.com/love4taylor/openai-search-mcp/internal/server"
)

func main() {
	cfg := config.Parse()

	if err := server.Run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}
