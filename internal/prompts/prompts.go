package prompts

import "github.com/mark3labs/mcp-go/server"

// RegisterAll registers every MCP prompt on the server. Only read-oriented
// strategies are included — this server exposes no write tools.
func RegisterAll(s *server.MCPServer) {
	addReadDesignStrategy(s)
	addAnnotationConversionStrategy(s)
	addReactionToConnectorStrategy(s)
}
