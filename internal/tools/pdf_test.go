package tools

import (
	"bytes"
	"encoding/base64"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// samplePDF produces a minimal but valid one-page PDF in memory.
func samplePDF(t *testing.T) []byte {
	t.Helper()
	const spec = `{"paper":"A4P","pages":{"1":{"content":{}}}}`
	var buf bytes.Buffer
	if err := api.Create(nil, bytes.NewReader([]byte(spec)), &buf, nil); err != nil {
		t.Fatalf("samplePDF: %v", err)
	}
	return buf.Bytes()
}

// ── decodeFramePDFs ──────────────────────────────────────────────────────────

func TestDecodeFramePDFs_TwoFrames(t *testing.T) {
	pdf := samplePDF(t)
	b64 := base64.StdEncoding.EncodeToString(pdf)

	data := map[string]any{
		"frames": []any{
			map[string]any{"nodeId": "1:1", "nodeName": "Frame 1", "base64": b64},
			map[string]any{"nodeId": "1:2", "nodeName": "Frame 2", "base64": b64},
		},
	}

	pages, err := decodeFramePDFs(data)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(pages) != 2 {
		t.Fatalf("got %d pages, want 2", len(pages))
	}
	for i, page := range pages {
		if !bytes.Equal(page, pdf) {
			t.Errorf("page %d bytes differ from the encoded input", i)
		}
	}
}

func TestDecodeFramePDFs_Rejects(t *testing.T) {
	cases := []struct {
		name string
		data any
	}{
		{"empty frames", map[string]any{"frames": []any{}}},
		{"missing frames key", map[string]any{}},
		{"blank base64", map[string]any{"frames": []any{map[string]any{"base64": ""}}}},
		{"bad base64", map[string]any{"frames": []any{map[string]any{"base64": "!!!"}}}},
		{"non-serialisable", make(chan int)},
	}
	for _, c := range cases {
		if _, err := decodeFramePDFs(c.data); err == nil {
			t.Errorf("%s: expected an error", c.name)
		}
	}
}

// ── stitchPDFs ───────────────────────────────────────────────────────────────

func TestStitchPDFs_SinglePage(t *testing.T) {
	pdf := samplePDF(t)
	merged, err := stitchPDFs([][]byte{pdf})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(merged) == 0 {
		t.Fatal("merged output is empty")
	}
	if !bytes.HasPrefix(merged, []byte("%PDF")) {
		t.Error("merged output lacks %PDF header")
	}
}

func TestStitchPDFs_MultiPageIsValid(t *testing.T) {
	pdf := samplePDF(t)
	merged, err := stitchPDFs([][]byte{pdf, pdf, pdf})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := api.Validate(bytes.NewReader(merged), nil); err != nil {
		t.Errorf("pdfcpu rejects the merged document: %v", err)
	}
}

func TestStitchPDFs_Rejects(t *testing.T) {
	if _, err := stitchPDFs(nil); err == nil {
		t.Error("nil input should fail")
	}
	if _, err := stitchPDFs([][]byte{}); err == nil {
		t.Error("empty input should fail")
	}
	if _, err := stitchPDFs([][]byte{[]byte("not a pdf")}); err == nil {
		t.Error("garbage input should fail")
	}
}
