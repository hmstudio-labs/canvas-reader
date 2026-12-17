package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// stubSender replays a canned dispatch result; it records the last command
// it was asked to run.
type stubSender struct {
	reply protocol.Reply
	err   error

	lastCommand string
	lastNodeIDs []string
	lastParams  map[string]any
}

func (s *stubSender) Dispatch(_ context.Context, command string, nodeIDs []string, params map[string]any) (protocol.Reply, error) {
	s.lastCommand = command
	s.lastNodeIDs = nodeIDs
	s.lastParams = params
	return s.reply, s.err
}

// ── formatFromExtension ──────────────────────────────────────────────────────

func TestFormatFromExtension(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{"a.png", "PNG"},
		{"a.SVG", "SVG"},
		{"a.jpg", "JPG"},
		{"a.jpeg", "JPG"},
		{"a.pdf", "PDF"},
		{"a.gif", ""},
		{"a", ""},
	}
	for _, c := range cases {
		if got := formatFromExtension(c.path); got != c.want {
			t.Errorf("formatFromExtension(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

// ── resolveTarget ────────────────────────────────────────────────────────────

func TestResolveTarget(t *testing.T) {
	root := t.TempDir()

	insideRel, err := resolveTarget("output/img.png", root)
	if err != nil {
		t.Fatalf("relative path rejected: %v", err)
	}
	if insideRel != filepath.Join(root, "output", "img.png") {
		t.Errorf("relative path resolved to %q", insideRel)
	}

	insideAbs, err := resolveTarget(filepath.Join(root, "x.png"), root)
	if err != nil {
		t.Fatalf("absolute path rejected: %v", err)
	}
	if insideAbs != filepath.Join(root, "x.png") {
		t.Errorf("absolute path resolved to %q", insideAbs)
	}

	for _, bad := range []string{"../outside.png", "/etc/passwd"} {
		if _, err := resolveTarget(bad, root); err == nil {
			t.Errorf("path %q should have been rejected", bad)
		}
	}
}

// ── pickFormat ───────────────────────────────────────────────────────────────

func TestPickFormat(t *testing.T) {
	cases := []struct {
		item, def, target, want string
		wantErr                 bool
	}{
		{"SVG", "", "out/a.svg", "SVG", false},
		{"", "JPG", "out/a.jpg", "JPG", false},
		{"", "", "out/a.png", "PNG", false},
		{"", "", "out/a.bin", "PNG", false}, // no extension — PNG fallback
		{"PNG", "", "out/a.svg", "", true},  // conflict with extension
	}
	for _, c := range cases {
		got, err := pickFormat(c.item, c.def, c.target)
		if c.wantErr {
			if err == nil {
				t.Errorf("pickFormat(%q,%q,%q) should fail", c.item, c.def, c.target)
			}
			continue
		}
		if err != nil {
			t.Errorf("pickFormat(%q,%q,%q): %v", c.item, c.def, c.target, err)
			continue
		}
		if got != c.want {
			t.Errorf("pickFormat(%q,%q,%q) = %q, want %q", c.item, c.def, c.target, got, c.want)
		}
	}
}

// ── decodeSaveRequest ────────────────────────────────────────────────────────

func TestDecodeSaveRequest(t *testing.T) {
	raw := map[string]any{"nodeId": "1:1", "outputPath": "out/a.png", "format": "PNG", "scale": float64(2)}
	item, err := decodeSaveRequest(raw)
	if err != nil {
		t.Fatalf("decodeSaveRequest: %v", err)
	}
	if item.NodeID != "1:1" || item.OutputPath != "out/a.png" || item.Format != "PNG" || item.Scale != 2 {
		t.Errorf("decoded item = %+v", item)
	}

	if _, err := decodeSaveRequest(make(chan int)); err == nil {
		t.Error("non-serialisable input should fail")
	}
}

// ── decodeRender ─────────────────────────────────────────────────────────────

func TestDecodeRender(t *testing.T) {
	data := map[string]any{
		"exports": []any{
			map[string]any{"nodeId": "1:1", "nodeName": "Frame", "base64": "AAAA", "width": float64(10), "height": float64(20)},
		},
	}
	render, err := decodeRender(data, "1:1")
	if err != nil {
		t.Fatalf("decodeRender: %v", err)
	}
	if render.NodeID != "1:1" || render.Base64 != "AAAA" || render.Width != 10 || render.Height != 20 {
		t.Errorf("render = %+v", render)
	}

	if _, err := decodeRender(map[string]any{}, "9:9"); err == nil {
		t.Error("empty exports should be an error naming the node")
	}
}

// ── persist ──────────────────────────────────────────────────────────────────

func TestPersist_WritesAndDecodes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "img.png")
	payload := []byte("fake image bytes")

	n, err := persist(base64.StdEncoding.EncodeToString(payload), path)
	if err != nil {
		t.Fatalf("persist: %v", err)
	}
	if n != len(payload) {
		t.Errorf("wrote %d bytes, want %d", n, len(payload))
	}

	// A second write to the same path must be refused, not clobber.
	if _, err := persist(base64.StdEncoding.EncodeToString(payload), path); err == nil {
		t.Error("overwriting an existing file should fail")
	}
}

func TestPersist_BadBase64(t *testing.T) {
	dir := t.TempDir()
	if _, err := persist("!!!not-base64!!!", filepath.Join(dir, "out.png")); err == nil {
		t.Error("invalid base64 should fail")
	}
}

// ── runSaveScreenshots end-to-end with a stub sender ─────────────────────────

func TestRunSaveScreenshots_Batch(t *testing.T) {
	dir := t.TempDir()

	// The plugin answers the first render and goes quiet for the rest.
	sender := &flakySender{}

	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{
		"items": []any{
			map[string]any{"nodeId": "1:1", "outputPath": filepath.Join(dir, "a.png")},
			map[string]any{"nodeId": "2:2", "outputPath": filepath.Join(dir, "b.png")},
		},
	}

	result, err := runSaveScreenshotsIn(context.Background(), sender, req, dir)
	if err != nil {
		t.Fatalf("runSaveScreenshots: %v", err)
	}
	if result.IsError {
		t.Fatal("per-item failures must not fail the whole tool call")
	}

	text, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("expected text content, got %T", result.Content[0])
	}
	var summary struct {
		Total     int `json:"total"`
		Succeeded int `json:"succeeded"`
		Failed    int `json:"failed"`
		HasErrors bool `json:"hasErrors"`
		Results   []struct {
			Success bool   `json:"success"`
			Error   string `json:"error"`
		} `json:"results"`
	}
	if err := json.Unmarshal([]byte(text.Text), &summary); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if summary.Total != 2 || summary.Succeeded != 1 || summary.Failed != 1 || !summary.HasErrors {
		t.Errorf("summary = %+v, want 2/1/1 with errors", summary)
	}
	if summary.Results[0].Success != true {
		t.Errorf("first item should have succeeded: %+v", summary.Results[0])
	}
	if summary.Results[1].Success != false || summary.Results[1].Error == "" {
		t.Errorf("second item should carry an error: %+v", summary.Results[1])
	}
}

// flakySender answers only the very first render with a real payload.
type flakySender struct {
	calls int
}

func (f *flakySender) Dispatch(_ context.Context, command string, nodeIDs []string, params map[string]any) (protocol.Reply, error) {
	f.calls++
	if f.calls == 1 {
		return protocol.Reply{Data: map[string]any{
			"exports": []any{map[string]any{
				"nodeId": nodeIDs[0], "nodeName": "Frame",
				"base64": base64.StdEncoding.EncodeToString([]byte("img")),
				"width":  float64(4), "height": float64(6),
			}},
		}}, nil
	}
	return protocol.Reply{Data: map[string]any{"exports": []any{}}}, nil
}
