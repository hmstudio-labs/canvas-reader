package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mark3labs/mcp-go/mcp"
)

// ── save_screenshots ─────────────────────────────────────────────────────────

// saveRequest is one entry of the save_screenshots items array.
type saveRequest struct {
	NodeID     string  `json:"nodeId"`
	OutputPath string  `json:"outputPath"`
	Format     string  `json:"format,omitempty"`
	Scale      float64 `json:"scale,omitempty"`
}

// saveOutcome is the per-item entry of the save_screenshots result. The JSON
// keys are part of the user-visible tool output and must not change.
type saveOutcome struct {
	Index        int     `json:"index"`
	NodeID       string  `json:"nodeId"`
	NodeName     string  `json:"nodeName,omitempty"`
	OutputPath   string  `json:"outputPath"`
	Format       string  `json:"format,omitempty"`
	Width        float64 `json:"width,omitempty"`
	Height       float64 `json:"height,omitempty"`
	BytesWritten int     `json:"bytesWritten,omitempty"`
	Success      bool    `json:"success"`
	Error        string  `json:"error,omitempty"`
}

// runSaveScreenshots renders each requested node through the plugin and
// writes the returned image bytes under the server's working directory.
func runSaveScreenshots(ctx context.Context, sender Sender, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	root, err := os.Getwd()
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("getwd: %v", err)), nil
	}
	return runSaveScreenshotsIn(ctx, sender, req, root)
}

// runSaveScreenshotsIn is the testable core of runSaveScreenshots; root
// acts as the sandbox for every outputPath.
func runSaveScreenshotsIn(ctx context.Context, sender Sender, req mcp.CallToolRequest, root string) (*mcp.CallToolResult, error) {
	rawItems, _ := req.GetArguments()["items"].([]interface{})
	defaultFormat, _ := req.GetArguments()["format"].(string)
	defaultScale, _ := req.GetArguments()["scale"].(float64)

	outcomes := make([]saveOutcome, 0, len(rawItems))
	succeeded, failed := 0, 0

	for i, rawItem := range rawItems {
		item, err := decodeSaveRequest(rawItem)
		if err != nil {
			outcomes = append(outcomes, saveOutcome{Index: i, Error: err.Error()})
			failed++
			continue
		}

		outcome := saveOne(ctx, sender, item, i, root, defaultFormat, defaultScale)
		outcomes = append(outcomes, outcome)
		if outcome.Success {
			succeeded++
		} else {
			failed++
		}
	}

	out, err := json.Marshal(map[string]interface{}{
		"total":     len(outcomes),
		"succeeded": succeeded,
		"failed":    failed,
		"hasErrors": failed > 0,
		"results":   outcomes,
	})
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal results: %v", err)), nil
	}
	return mcp.NewToolResultText(string(out)), nil
}

// saveOne handles a single item: resolve the target path, agree on a
// format, ask the plugin for the render, and write it to disk. Any failure
// is captured in the outcome rather than aborting the batch.
func saveOne(ctx context.Context, sender Sender, item saveRequest, index int, root, defaultFormat string, defaultScale float64) saveOutcome {
	base := saveOutcome{Index: index, NodeID: item.NodeID, OutputPath: item.OutputPath}

	target, err := resolveTarget(item.OutputPath, root)
	if err != nil {
		base.Error = err.Error()
		return base
	}

	format, err := pickFormat(item.Format, defaultFormat, target)
	if err != nil {
		base.OutputPath = target
		base.Error = err.Error()
		return base
	}

	scale := item.Scale
	if scale <= 0 {
		scale = defaultScale
	}
	params := map[string]interface{}{"format": format}
	if scale > 0 {
		params["scale"] = scale
	}

	reply, err := sender.Dispatch(ctx, "get_screenshot", []string{item.NodeID}, params)
	base.OutputPath = target
	if err != nil {
		base.Error = err.Error()
		return base
	}
	if reply.Error != "" {
		base.Error = reply.Error
		return base
	}

	render, err := decodeRender(reply.Data, item.NodeID)
	if err != nil {
		base.Error = err.Error()
		return base
	}

	written, err := persist(render.Base64, target)
	if err != nil {
		base.Error = err.Error()
		return base
	}

	return saveOutcome{
		Index:        index,
		NodeID:       render.NodeID,
		NodeName:     render.NodeName,
		OutputPath:   target,
		Format:       format,
		Width:        render.Width,
		Height:       render.Height,
		BytesWritten: written,
		Success:      true,
	}
}

// renderPayload mirrors one entry of the plugin's get_screenshot reply.
type renderPayload struct {
	NodeID   string  `json:"nodeId"`
	NodeName string  `json:"nodeName"`
	Base64   string  `json:"base64"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
}

// decodeRender pulls the first export out of the plugin's `{exports:[...]}`
// reply shape.
func decodeRender(data interface{}, nodeID string) (renderPayload, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return renderPayload{}, err
	}
	var wrapper struct {
		Exports []renderPayload `json:"exports"`
	}
	if err := json.Unmarshal(b, &wrapper); err != nil {
		return renderPayload{}, err
	}
	if len(wrapper.Exports) == 0 {
		return renderPayload{}, fmt.Errorf("plugin returned no export payload for nodeId %s", nodeID)
	}
	return wrapper.Exports[0], nil
}

// persist decodes base64 image data and writes it to target. Existing files
// are never clobbered (O_EXCL).
func persist(b64, target string) (int, error) {
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return 0, fmt.Errorf("base64 decode: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return 0, fmt.Errorf("mkdir: %w", err)
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		if os.IsExist(err) {
			return 0, fmt.Errorf("refusing to overwrite existing file: %s", target)
		}
		return 0, err
	}
	defer f.Close()
	n, err := f.Write(data)
	return n, err
}

// resolveTarget cleans outputPath and refuses anything that ends up outside
// the working directory, which acts as the sandbox root.
func resolveTarget(outputPath, root string) (string, error) {
	abs := outputPath
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, outputPath)
	}
	target := filepath.Clean(abs)

	rel, err := filepath.Rel(root, target)
	if err != nil {
		return "", fmt.Errorf("path escapes the sandbox root %q", root)
	}
	// Forward slashes first, so Windows-style "C:\.." tricks still get caught.
	if strings.HasPrefix(filepath.ToSlash(rel), "..") {
		return "", fmt.Errorf("path escapes the sandbox root %q", root)
	}
	return target, nil
}

// pickFormat settles on an export format: the item's format wins, then the
// call-level default, then whatever the file extension implies, then PNG.
// A mismatch with the extension is an error rather than a surprise.
func pickFormat(itemFormat, defaultFormat, target string) (string, error) {
	chosen := itemFormat
	if chosen == "" {
		chosen = defaultFormat
	}
	derived := formatFromExtension(target)
	if chosen == "" {
		chosen = derived
	}
	if chosen == "" {
		chosen = "PNG"
	}
	if derived != "" && chosen != derived {
		return "", fmt.Errorf("requested format %s does not match extension-derived format %q", chosen, derived)
	}
	return chosen, nil
}

// formatFromExtension maps a file extension to an export format name.
func formatFromExtension(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "PNG"
	case ".svg":
		return "SVG"
	case ".jpg", ".jpeg":
		return "JPG"
	case ".pdf":
		return "PDF"
	}
	return ""
}

// decodeSaveRequest re-marshals one raw items entry into a saveRequest.
func decodeSaveRequest(raw interface{}) (saveRequest, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return saveRequest{}, err
	}
	var item saveRequest
	if err := json.Unmarshal(b, &item); err != nil {
		return saveRequest{}, err
	}
	return item, nil
}
