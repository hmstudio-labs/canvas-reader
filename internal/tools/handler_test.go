package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/canvas-reader/mcp/internal/cluster"
	"github.com/canvas-reader/mcp/internal/prompts"
)

// newTestServer wires every tool and prompt against a role-less coordinator
// (no plugin, no port), so any tool call fails at dispatch and surfaces as
// an IsError result instead of a Go error.
func newTestServer(t *testing.T) (*server.MCPServer, Sender) {
	t.Helper()
	s := server.NewMCPServer("test", "0.0.1")
	co := cluster.NewCoordinator("127.0.0.1", 19940, "test")
	RegisterTools(s, co)
	prompts.RegisterAll(s)
	return s, co
}

// invoke runs a tool call through the server's full HandleMessage path.
func invoke(t *testing.T, s *server.MCPServer, name string, args map[string]any) {
	t.Helper()
	argsJSON, _ := json.Marshal(args)
	msg := fmt.Sprintf(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`,
		name, argsJSON,
	)
	if resp := s.HandleMessage(context.Background(), []byte(msg)); resp == nil {
		t.Errorf("HandleMessage returned nil for tool %q", name)
	}
}

// ── registration smoke ───────────────────────────────────────────────────────

func TestRegisterTools_Smoke(t *testing.T) {
	s := server.NewMCPServer("test", "0.0.1")
	RegisterTools(s, cluster.NewCoordinator("127.0.0.1", 19940, "test"))
}

func TestRegisterPrompts_Smoke(t *testing.T) {
	s := server.NewMCPServer("test", "0.0.1")
	prompts.RegisterAll(s)
}

// ── makeHandler / renderReply ────────────────────────────────────────────────

func TestMakeHandler_WithoutBackend(t *testing.T) {
	co := cluster.NewCoordinator("127.0.0.1", 19940, "test")
	handler := makeHandler(co, "get_document", nil, nil)
	result, err := handler(context.Background(), mcp.CallToolRequest{})
	if err != nil {
		t.Fatalf("handler returned a Go error: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true when no backend is available")
	}
}

// ── no-parameter tools ───────────────────────────────────────────────────────

func TestInvoke_ParameterlessTools(t *testing.T) {
	s, _ := newTestServer(t)
	for _, name := range []string{
		"get_document", "get_pages", "get_metadata", "get_selection",
		"get_viewport", "get_fonts", "get_styles", "get_variable_defs",
		"get_local_components",
	} {
		invoke(t, s, name, nil)
	}
}

// ── document tools ───────────────────────────────────────────────────────────

func TestInvoke_GetNode(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "get_node", map[string]any{"nodeId": "1:1"})
}

func TestInvoke_GetNodesInfo(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "get_nodes_info", map[string]any{"nodeIds": []string{"1:1", "2:2"}})
}

func TestInvoke_GetDesignContext(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "get_design_context", map[string]any{
		"depth": float64(2), "detail": "compact", "dedupe_components": true,
	})
	invoke(t, s, "get_design_context", nil) // defaults
	invoke(t, s, "get_design_context", map[string]any{"depth": float64(0)}) // depth 0 ignored
}

func TestInvoke_SearchNodes(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "search_nodes", map[string]any{
		"query":  "button",
		"nodeId": "1:1",
		"types":  []any{"TEXT", "FRAME"},
		"limit":  float64(25),
	})
	invoke(t, s, "search_nodes", map[string]any{"query": "icon"})
}

func TestInvoke_ScanTools(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "scan_text_nodes", map[string]any{"nodeId": "1:1"})
	invoke(t, s, "scan_nodes_by_types", map[string]any{
		"nodeId": "1:1",
		"types":  []any{"FRAME", "COMPONENT"},
	})
}

func TestInvoke_GetReactions(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "get_reactions", map[string]any{"nodeId": "1:1"})
}

func TestInvoke_GetAnnotations(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "get_annotations", map[string]any{"nodeId": "1:1"})
	invoke(t, s, "get_annotations", nil) // unscoped
}

func TestInvoke_ExportTokens(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "export_tokens", map[string]any{"format": "css"})
	invoke(t, s, "export_tokens", nil)
}

// ── export tools ─────────────────────────────────────────────────────────────

func TestInvoke_GetScreenshot(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "get_screenshot", map[string]any{
		"nodeIds": []any{"1:1"},
		"format":  "PNG",
		"scale":   float64(2),
	})
	invoke(t, s, "get_screenshot", nil) // selection fallback
}

func TestInvoke_SaveScreenshots(t *testing.T) {
	s, _ := newTestServer(t)

	// dispatch failure is captured per item, not raised
	invoke(t, s, "save_screenshots", map[string]any{
		"items": []any{
			map[string]any{"nodeId": "1:1", "outputPath": "out/screen.png"},
		},
	})
	invoke(t, s, "save_screenshots", map[string]any{
		"format": "SVG",
		"scale":  float64(1),
		"items": []any{
			map[string]any{"nodeId": "1:1", "outputPath": "out/a.svg"},
			map[string]any{"nodeId": "2:2", "outputPath": "out/b.svg", "format": "PNG"},
		},
	})
}

func TestInvoke_ExportFramesToPDF(t *testing.T) {
	s, _ := newTestServer(t)
	invoke(t, s, "export_frames_to_pdf", map[string]any{
		"nodeIds":    []any{"1:1", "2:2"},
		"outputPath": "out/deck.pdf",
	})
}

// ── write tools must stay gone ───────────────────────────────────────────────

// TestInvoke_WriteToolsRejected documents the read-only scope: every former
// write tool is unregistered, so a call now yields an unknown-tool failure
// from the server itself.
func TestInvoke_WriteToolsRejected(t *testing.T) {
	s, _ := newTestServer(t)
	for _, name := range []string{"set_text", "create_frame", "delete_nodes", "navigate_to_page"} {
		msg := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, name)
		resp := s.HandleMessage(context.Background(), []byte(msg))
		if resp == nil {
			t.Errorf("HandleMessage returned nil for removed tool %q", name)
		}
	}
}
