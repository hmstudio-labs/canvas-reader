package tools

import (
	"context"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func registerExportTools(s *server.MCPServer, sender Sender) {
	s.AddTool(mcp.NewTool("get_screenshot",
		mcp.WithDescription("Render one or more nodes and hand back the image as base64 text inside the tool result — nothing touches the filesystem. When you want real files on disk and no base64 in the response, call save_screenshots instead."),
		mcp.WithArray("nodeIds",
			mcp.Description("Optional node IDs to export, colon format. If empty, exports current selection."),
			mcp.WithStringItems(),
		),
		mcp.WithString("format",
			mcp.Description("Export format: PNG (default), SVG, JPG, or PDF"),
		),
		mcp.WithNumber("scale",
			mcp.Description("Export scale for raster formats (default 2)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		params := map[string]interface{}{}
		if f, ok := req.GetArguments()["format"].(string); ok && f != "" {
			params["format"] = f
		}
		if sc, ok := req.GetArguments()["scale"].(float64); ok && sc > 0 {
			params["scale"] = sc
		}
		reply, err := sender.Dispatch(ctx, "get_screenshot", stringList(raw), params)
		return renderReply(reply, err)
	})

	s.AddTool(mcp.NewTool("export_frames_to_pdf",
		mcp.WithDescription("Export multiple frames as a single multi-page PDF file. Each frame becomes one page in order. Ideal for pitch decks, proposals, and slide exports."),
		mcp.WithArray("nodeIds",
			mcp.Required(),
			mcp.Description("Ordered list of frame node IDs to export as PDF pages, colon format e.g. '4029:12345'"),
			mcp.WithStringItems(),
		),
		mcp.WithString("outputPath",
			mcp.Required(),
			mcp.Description("File path to write the PDF to, must end in .pdf (relative to working directory or absolute)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw, _ := req.GetArguments()["nodeIds"].([]interface{})
		outputPath, _ := req.GetArguments()["outputPath"].(string)
		if outputPath == "" {
			return mcp.NewToolResultError("outputPath is required"), nil
		}
		return runFramesToPDF(ctx, sender, stringList(raw), outputPath)
	})

	s.AddTool(mcp.NewTool("save_screenshots",
		mcp.WithDescription("Render several nodes and write each image straight to a local file. The result lists paths, sizes and dimensions — image bytes never appear in the response. Call get_screenshot instead when you need the data in memory."),
		mcp.WithArray("items",
			mcp.Required(),
			mcp.Description("List of {nodeId, outputPath, format?, scale?} objects"),
			mcp.Items(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"nodeId":     map[string]any{"type": "string", "description": "Node ID in colon format e.g. '4029:12345'"},
					"outputPath": map[string]any{"type": "string", "description": "File path to write the image to"},
					"format":     map[string]any{"type": "string", "description": "Export format: PNG, SVG, JPG, or PDF"},
					"scale":      map[string]any{"type": "number", "description": "Export scale for raster formats"},
				},
				"required": []string{"nodeId", "outputPath"},
			}),
		),
		mcp.WithString("format",
			mcp.Description("Default export format: PNG (default), SVG, JPG, or PDF"),
		),
		mcp.WithNumber("scale",
			mcp.Description("Default export scale for raster formats (default 2)"),
		),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return runSaveScreenshots(ctx, sender, req)
	})
}
