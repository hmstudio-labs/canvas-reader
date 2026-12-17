package main

import (
	"context"
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/mark3labs/mcp-go/server"

	"github.com/canvas-reader/mcp/internal/cluster"
	"github.com/canvas-reader/mcp/internal/prompts"
	"github.com/canvas-reader/mcp/internal/tools"
)

// version is injected at build time:
// go build -ldflags "-X main.version=1.0.0" ./cmd/canvas-reader-mcp
var version = "dev"

var logger = log.New(os.Stderr, "", 0)

func main() {
	ip := flag.String("ip", "127.0.0.1", "IP address to listen on (use 0.0.0.0 to accept remote connections)")
	port := flag.Int("port", 1994, "port to listen on")
	flag.Parse()

	parsedIP := net.ParseIP(*ip)
	if parsedIP == nil {
		logger.Fatalf("invalid IP address: %q", *ip)
	}
	if !parsedIP.IsLoopback() {
		logger.Printf("WARNING: binding to %s — server will be reachable from the network with no authentication", *ip)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	coordinator := cluster.NewCoordinator(*ip, *port, version)
	supervisor := cluster.NewSupervisor(*ip, *port, coordinator)

	if err := supervisor.Start(ctx); err != nil {
		logger.Fatalf("cluster start: %v", err)
	}

	logger.Printf("Starting canvas-reader-mcp %s (role: %s)", version, coordinator.RoleName())

	s := server.NewMCPServer("canvas-reader-mcp", version)
	tools.RegisterTools(s, coordinator)
	prompts.RegisterAll(s)

	go func() {
		<-ctx.Done()
		logger.Printf("Shutting down...")
		supervisor.Stop()
		coordinator.Stop()
	}()

	if err := server.ServeStdio(s); err != nil {
		logger.Fatalf("mcp serve: %v", err)
	}
}
