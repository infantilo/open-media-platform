package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var version = "dev"

func newServer(c *config) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "omp-mcp", Version: version}, nil)
	addPrompts(s)
	register(s, c)
	return s
}

func main() {
	// stdout gehört allein dem Protokoll; Meldungen gehen nach stderr — nie mit Token.
	c, err := loadConfig(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "omp-mcp:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	web, err := loadHTTPConfig(os.Getenv, c.token)
	if err != nil {
		fmt.Fprintln(os.Stderr, "omp-mcp:", err)
		os.Exit(1)
	}
	fmt.Fprintln(os.Stderr, "omp-mcp", version, "verbunden mit", c.base.Host)
	if web != nil {
		err = web.serve(ctx, newServer(c))
	} else {
		err = newServer(c).Run(ctx, &mcp.StdioTransport{})
	}
	if err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "omp-mcp:", err)
		os.Exit(1)
	}
}
