package tools

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func registerStyleTools(s *server.MCPServer, sender Sender) {
	s.AddTool(mcp.NewTool("get_styles",
		mcp.WithDescription("Get all local styles in the document (paint, text, effect, and grid). Returns each style's ID, name, type, and properties, so downstream work can reference styles by ID. For design tokens (variables), use get_variable_defs instead."),
	), makeHandler(sender, "get_styles", nil, nil))

	s.AddTool(mcp.NewTool("get_variable_defs",
		mcp.WithDescription("Get all local variable definitions: collections, modes, and values. Variables are Figma's design token system."),
	), makeHandler(sender, "get_variable_defs", nil, nil))

	s.AddTool(mcp.NewTool("get_local_components",
		mcp.WithDescription("Get all components defined in the current Figma file."),
	), makeHandler(sender, "get_local_components", nil, nil))

	s.AddTool(mcp.NewTool("get_annotations",
		mcp.WithDescription("Get dev-mode annotations in the current document or scoped to a specific node. Returns annotation objects with label text, measurement type, and the ID of the annotated node. Omit nodeId to retrieve all annotations on the current page."),
		mcp.WithString("nodeId",
			mcp.Description("Optional — scope results to annotations on this node and its descendants, colon format e.g. '4029:12345'"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if id, ok := req.GetArguments()["nodeId"].(string); ok && id != "" {
			params["nodeId"] = id
		}
		reply, err := sender.Dispatch(ctx, "get_annotations", nil, params)
		return renderReply(reply, err)
	})

	s.AddTool(mcp.NewTool("export_tokens",
		mcp.WithDescription("Export all design tokens (variables and paint styles) as JSON or CSS custom properties. Ideal for bridging Figma variables into your codebase."),
		mcp.WithString("format", mcp.Description("Output format: json (default) or css")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		params := map[string]interface{}{}
		if f, ok := req.GetArguments()["format"].(string); ok && f != "" {
			params["format"] = f
		}
		reply, err := sender.Dispatch(ctx, "export_tokens", nil, params)
		return renderReply(reply, err)
	})
}
