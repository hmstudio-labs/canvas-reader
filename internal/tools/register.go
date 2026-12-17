// Package tools exposes the Figma MCP tool set: registration of every tool,
// the handlers that translate MCP calls into plugin commands, and the local
// helpers for tools that post-process plugin output (screenshot saving, PDF
// merging).
package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// Sender is the only thing the handlers need from the routing layer.
// *cluster.Coordinator implements it; declaring the interface here keeps
// this package decoupled from the cluster implementation.
type Sender interface {
	Dispatch(ctx context.Context, command string, nodeIDs []string, params map[string]any) (protocol.Reply, error)
}

// RegisterTools adds the full read-only tool set to the MCP server.
func RegisterTools(s *server.MCPServer, sender Sender) {
	registerDocumentTools(s, sender)
	registerStyleTools(s, sender)
	registerExportTools(s, sender)
}

// ── handler plumbing ─────────────────────────────────────────────────────────

// makeHandler builds a handler for tools whose arguments are fully
// determined at registration time (no per-call input).
func makeHandler(sender Sender, command string, nodeIDs []string, params map[string]any) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		reply, err := sender.Dispatch(ctx, command, nodeIDs, params)
		return renderReply(reply, err)
	}
}

// renderReply converts a plugin reply into an MCP result. Problems are
// reported as IsError results rather than Go errors so the LLM sees them.
func renderReply(reply protocol.Reply, err error) (*mcp.CallToolResult, error) {
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if reply.Error != "" {
		return mcp.NewToolResultError(reply.Error), nil
	}
	text, err := json.Marshal(reply.Data)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal response: %v", err)), nil
	}
	return mcp.NewToolResultText(string(text)), nil
}

// stringList narrows a decoded JSON array down to its string members,
// silently skipping anything else.
func stringList(raw []interface{}) []string {
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
