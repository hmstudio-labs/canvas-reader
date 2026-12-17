package validate

import "testing"

func TestIsNodeID(t *testing.T) {
	accepted := []string{"4029:12345", "0:1", "I44:9;44:3", "I2167:9091;186:1579;186:1745"}
	for _, id := range accepted {
		if !IsNodeID(id) {
			t.Errorf("%q should be accepted", id)
		}
	}
	rejected := []string{"", "4029-12345", "4029:12345:6789", "abc:def", "4029:", ":12345", "4029"}
	for _, id := range rejected {
		if IsNodeID(id) {
			t.Errorf("%q should be rejected", id)
		}
	}
}

func TestNormalizeID(t *testing.T) {
	table := []struct{ in, want string }{
		{"4029-12345", "4029:12345"},
		{"4029:12345", "4029:12345"}, // already colon format
		{"not-a-node-id", "not-a-node-id"}, // hyphens but not an ID
		{"", ""},
	}
	for _, c := range table {
		if got := NormalizeID(c.in); got != c.want {
			t.Errorf("NormalizeID(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestCheckReadTools walks the argument rules for every read tool that
// survives in this build, asserting each rejects its minimal bad case and
// accepts the well-formed case.
func TestCheckReadTools(t *testing.T) {
	bad := []struct{ tool string; nodeIDs []string; params map[string]any }{
		{"get_node", nil, nil},
		{"get_node", []string{"4029-12345"}, nil},
		{"get_reactions", nil, nil},
		{"get_nodes_info", nil, nil},
		{"get_nodes_info", []string{"bad"}, nil},
		{"export_frames_to_pdf", nil, nil},
		{"get_screenshot", []string{"oops"}, nil},
		{"get_screenshot", []string{"1:1"}, map[string]any{"format": "GIF"}},
		{"save_screenshots", nil, nil},
		{"save_screenshots", nil, map[string]any{"items": []any{}}},
		{"save_screenshots", nil, map[string]any{"items": []any{"x"}}},
		{"save_screenshots", nil, map[string]any{"items": []any{map[string]any{"nodeId": "1:1"}}}},
		{"save_screenshots", nil, map[string]any{"items": []any{map[string]any{"nodeId": "bad", "outputPath": "a.png"}}}},
		{"get_design_context", nil, map[string]any{"depth": float64(-1)}},
		{"get_design_context", nil, map[string]any{"detail": "verbose"}},
		{"search_nodes", nil, nil},
		{"search_nodes", nil, map[string]any{"query": "btn", "nodeId": "1-1"}},
		{"search_nodes", nil, map[string]any{"query": "btn", "limit": float64(0)}},
		{"scan_text_nodes", nil, nil},
		{"scan_nodes_by_types", nil, map[string]any{"nodeId": "1:1"}},
	}
	for _, c := range bad {
		if msg := Check(c.tool, c.nodeIDs, c.params); msg == "" {
			t.Errorf("Check(%s, %v, %v) accepted a call that should fail", c.tool, c.nodeIDs, c.params)
		}
	}

	good := []struct{ tool string; nodeIDs []string; params map[string]any }{
		{"get_node", []string{"4029:12345"}, nil},
		{"get_reactions", []string{"I44:9;44:3"}, nil},
		{"get_nodes_info", []string{"1:1", "2:2"}, nil},
		{"export_frames_to_pdf", []string{"1:1"}, nil},
		{"get_screenshot", []string{"1:1"}, map[string]any{"format": "SVG"}},
		{"get_screenshot", nil, nil}, // nodeIds optional — selection fallback
		{"save_screenshots", nil, map[string]any{"items": []any{map[string]any{"nodeId": "1:1", "outputPath": "out/a.png"}}}},
		{"get_design_context", nil, map[string]any{"depth": float64(2), "detail": "compact"}},
		{"search_nodes", nil, map[string]any{"query": "btn", "limit": float64(10)}},
		{"scan_text_nodes", nil, map[string]any{"nodeId": "1:1"}},
		{"scan_nodes_by_types", nil, map[string]any{"nodeId": "1:1", "types": []any{"FRAME"}}},
		{"unknown_tool", nil, nil}, // no rules — passes through
	}
	for _, c := range good {
		if msg := Check(c.tool, c.nodeIDs, c.params); msg != "" {
			t.Errorf("Check(%s, %v, %v) = %q, want \"\"", c.tool, c.nodeIDs, c.params, msg)
		}
	}
}
