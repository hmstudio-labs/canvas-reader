package tools

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"io"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/pdfcpu/pdfcpu/pkg/api"
)

// runFramesToPDF exports the given frames via the plugin, stitches the
// per-frame PDFs together with pdfcpu, and writes the combined file.
func runFramesToPDF(ctx context.Context, sender Sender, nodeIDs []string, outputPath string) (*mcp.CallToolResult, error) {
	root, err := os.Getwd()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("getwd: %v", err)), nil
	}
	target, err := resolveTarget(outputPath, root)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if strings.ToLower(filepath.Ext(target)) != ".pdf" {
		return mcp.NewToolResultError("outputPath must have a .pdf extension"), nil
	}

	reply, err := sender.Dispatch(ctx, "export_frames_to_pdf", nodeIDs, nil)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if reply.Error != "" {
		return mcp.NewToolResultError(reply.Error), nil
	}

	pages, err := decodeFramePDFs(reply.Data)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	combined, err := stitchPDFs(pages)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("merge PDFs: %v", err)), nil
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("mkdir: %v", err)), nil
	}
	if _, statErr := os.Stat(target); statErr == nil {
		return mcp.NewToolResultError(fmt.Sprintf("file already exists: %s", target)), nil
	}
	if err := os.WriteFile(target, combined, 0o644); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("write file: %v", err)), nil
	}

	out, _ := json.Marshal(map[string]interface{}{
		"outputPath":   target,
		"bytesWritten": len(combined),
		"pageCount":    len(pages),
		"success":      true,
	})
	return mcp.NewToolResultText(string(out)), nil
}

// decodeFramePDFs parses the plugin reply `{frames:[{base64:...},...]}` and
// returns the raw PDF bytes for every frame.
func decodeFramePDFs(data interface{}) ([][]byte, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var wrapper struct {
		Frames []struct {
			Base64 string `json:"base64"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(b, &wrapper); err != nil {
		return nil, err
	}
	if len(wrapper.Frames) == 0 {
		return nil, errors.New("no PDF frames returned by plugin")
	}
	pages := make([][]byte, 0, len(wrapper.Frames))
	for i, frame := range wrapper.Frames {
		if frame.Base64 == "" {
			return nil, fmt.Errorf("frame %d has empty base64", i)
		}
		raw, err := base64.StdEncoding.DecodeString(frame.Base64)
		if err != nil {
			return nil, fmt.Errorf("frame %d: base64 decode: %w", i, err)
		}
		pages = append(pages, raw)
	}
	return pages, nil
}

// stitchPDFs merges single-page PDFs into one document via pdfcpu.
func stitchPDFs(pages [][]byte) ([]byte, error) {
	if len(pages) == 0 {
		return nil, errors.New("no pages to merge")
	}
	readers := make([]io.ReadSeeker, len(pages))
	for i, p := range pages {
		readers[i] = bytes.NewReader(p)
	}
	var buf bytes.Buffer
	if err := api.MergeRaw(readers, &buf, false, nil); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
