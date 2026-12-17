package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/canvas-reader/mcp/internal/protocol"
)

var proxyLogger = log.New(os.Stderr, "[proxy] ", 0)

// forwardTimeout bounds the whole proxied call. It is deliberately longer
// than the host's 30s plugin deadline so the host is always the side that
// reports the timeout.
const forwardTimeout = 35 * time.Second

// probeTimeout bounds a single /ping health check.
const probeTimeout = 2 * time.Second

// RemoteProxy relays tool calls from a follower process to the host over
// its /rpc endpoint, and implements the health probe used during elections.
type RemoteProxy struct {
	base   string
	client *http.Client
}

// NewRemoteProxy targets the host running at the given base URL
// (for example "http://127.0.0.1:1994").
func NewRemoteProxy(base string) *RemoteProxy {
	return &RemoteProxy{
		base:   base,
		client: &http.Client{Timeout: forwardTimeout},
	}
}

// Forward relays one tool call and maps the host's reply back into a
// protocol.Reply so callers see the same shape as a direct dispatch.
func (p *RemoteProxy) Forward(ctx context.Context, tool string, nodeIDs []string, params map[string]any) (protocol.Reply, error) {
	proxyLogger.Printf("relay %s nodeIDs=%v params=%v → %s/rpc", tool, nodeIDs, params, p.base)
	started := time.Now()

	body, err := json.Marshal(protocol.ToolCall{
		Tool:    tool,
		NodeIDs: nodeIDs,
		Params:  params,
	})
	if err != nil {
		return protocol.Reply{}, fmt.Errorf("marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/rpc", bytes.NewReader(body))
	if err != nil {
		return protocol.Reply{}, fmt.Errorf("new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		proxyLogger.Printf("relay %s request error: %v", tool, err)
		return protocol.Reply{}, fmt.Errorf("rpc call: %w", err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return protocol.Reply{}, fmt.Errorf("read response: %w", err)
	}

	var result protocol.ToolResult
	if err := json.Unmarshal(payload, &result); err != nil {
		return protocol.Reply{}, fmt.Errorf("unmarshal: %w", err)
	}

	if result.Error != "" {
		proxyLogger.Printf("relay %s failed in %dms: %s", tool, time.Since(started).Milliseconds(), result.Error)
		return protocol.Reply{Error: result.Error}, nil
	}

	proxyLogger.Printf("relay %s ok in %dms", tool, time.Since(started).Milliseconds())
	return protocol.Reply{Type: tool, Data: result.Data}, nil
}

// Probe reports whether the host answers /ping with a healthy status.
func (p *RemoteProxy) Probe(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/ping", nil)
	if err != nil {
		proxyLogger.Printf("probe request build: %v", err)
		return false
	}

	resp, err := p.client.Do(req)
	if err != nil {
		proxyLogger.Printf("probe %s failed: %v", p.base, err)
		return false
	}
	resp.Body.Close()
	healthy := resp.StatusCode == http.StatusOK
	proxyLogger.Printf("probe %s → %d (healthy=%v)", p.base, resp.StatusCode, healthy)
	return healthy
}
