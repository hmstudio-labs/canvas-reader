package tools

import (
	"context"
	"encoding/json"
	"testing"
)

// schemaTestResponse mirrors the slice of the tools/list reply this test
// inspects.
type schemaTestResponse struct {
	Result struct {
		Tools []struct {
			Name        string `json:"name"`
			InputSchema struct {
				Properties map[string]propertyShape `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	} `json:"result"`
}

type propertyShape struct {
	Type  string          `json:"type"`
	Items json.RawMessage `json:"items"`
}

// listRegisteredTools asks the server for its tool catalogue.
func listRegisteredTools(t *testing.T) schemaTestResponse {
	t.Helper()
	s, _ := newTestServer(t)
	raw := s.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
	if raw == nil {
		t.Fatal("tools/list returned nil")
	}
	b, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal tools/list: %v", err)
	}
	var resp schemaTestResponse
	if err := json.Unmarshal(b, &resp); err != nil {
		t.Fatalf("unmarshal tools/list: %v", err)
	}
	return resp
}

// TestToolSchemas_ArrayItemsHaveType guards the schema rule that every
// array-typed parameter declares items.type — its absence breaks some MCP
// clients' validation.
func TestToolSchemas_ArrayItemsHaveType(t *testing.T) {
	resp := listRegisteredTools(t)
	if len(resp.Result.Tools) == 0 {
		t.Fatal("tools/list came back empty")
	}

	for _, tool := range resp.Result.Tools {
		for param, prop := range tool.InputSchema.Properties {
			if prop.Type != "array" {
				continue
			}
			if len(prop.Items) == 0 || string(prop.Items) == "null" {
				t.Errorf("tool %q param %q: array has no items schema", tool.Name, param)
				continue
			}
			var items map[string]any
			if err := json.Unmarshal(prop.Items, &items); err != nil {
				t.Errorf("tool %q param %q: items is not a JSON object: %v", tool.Name, param, err)
				continue
			}
			if _, ok := items["type"]; !ok {
				t.Errorf("tool %q param %q: items.type missing", tool.Name, param)
			}
		}
	}
}

// TestToolSchemas_Count pins the exact read-only tool catalogue so an
// accidental drop (or an unwanted write tool sneaking back in) is caught.
func TestToolSchemas_Count(t *testing.T) {
	resp := listRegisteredTools(t)
	const want = 21
	if got := len(resp.Result.Tools); got != want {
		t.Errorf("expected %d tools, got %d", want, got)
	}
}

// TestToolSchemas_NoWriteTools fails if any write-era tool name reappears.
func TestToolSchemas_NoWriteTools(t *testing.T) {
	resp := listRegisteredTools(t)
	banned := map[string]bool{}
	for _, name := range []string{
		"set_text", "set_fills", "create_frame", "delete_nodes", "move_nodes",
		"navigate_to_page", "add_page", "set_reactions", "create_variable",
		"create_component", "swap_component", "apply_style_to_node",
	} {
		banned[name] = true
	}
	for _, tool := range resp.Result.Tools {
		if banned[tool.Name] {
			t.Errorf("write tool %q is registered but this build is read-only", tool.Name)
		}
	}
}
