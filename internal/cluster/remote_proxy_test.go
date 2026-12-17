package cluster

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// ── Probe ────────────────────────────────────────────────────────────────────

func TestProbe_HealthyServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ping" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	if !NewRemoteProxy(srv.URL).Probe(context.Background()) {
		t.Error("probe should succeed against a 200 /ping")
	}
}

func TestProbe_Unreachable(t *testing.T) {
	// Port 1 has nothing listening on it in any sane environment.
	p := NewRemoteProxy("http://127.0.0.1:1")
	if p.Probe(context.Background()) {
		t.Error("probe should fail when the host is unreachable")
	}
}

func TestProbe_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	if NewRemoteProxy(srv.URL).Probe(context.Background()) {
		t.Error("probe should treat non-200 as unhealthy")
	}
}

// ── Forward ──────────────────────────────────────────────────────────────────

func TestForward_Success(t *testing.T) {
	wantData := map[string]any{"id": "1:1", "name": "Frame"}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rpc" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var call protocol.ToolCall
		json.NewDecoder(r.Body).Decode(&call) //nolint:errcheck
		if call.Tool == "" {
			http.Error(w, "missing tool", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(protocol.ToolResult{Data: wantData}) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)

	reply, err := NewRemoteProxy(srv.URL).Forward(context.Background(), "get_node", []string{"1:1"}, nil)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if reply.Error != "" {
		t.Fatalf("unexpected error: %s", reply.Error)
	}
	if reply.Type != "get_node" {
		t.Errorf("reply.Type = %q, want get_node", reply.Type)
	}
	if reply.Data == nil {
		t.Error("reply data missing")
	}
}

func TestForward_HostReportsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(protocol.ToolResult{Error: "plugin connection not available"}) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)

	reply, err := NewRemoteProxy(srv.URL).Forward(context.Background(), "get_node", []string{"1:1"}, nil)
	if err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if reply.Error != "plugin connection not available" {
		t.Errorf("reply.Error = %q, want the host's error text", reply.Error)
	}
}

func TestForward_MalformedReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("not json")) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)

	if _, err := NewRemoteProxy(srv.URL).Forward(context.Background(), "get_node", []string{"1:1"}, nil); err == nil {
		t.Error("expected an error for a non-JSON reply")
	}
}

func TestForward_HostDown(t *testing.T) {
	p := NewRemoteProxy("http://127.0.0.1:1")
	if _, err := p.Forward(context.Background(), "get_node", []string{"1:1"}, nil); err == nil {
		t.Error("expected an error when the host is unreachable")
	}
}

func TestForward_CarriesArguments(t *testing.T) {
	var captured protocol.ToolCall

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&captured) //nolint:errcheck
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(protocol.ToolResult{Data: "ok"}) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)

	params := map[string]any{"text": "hello", "fontSize": float64(16)}
	NewRemoteProxy(srv.URL).Forward(context.Background(), "set_text", []string{"2:3"}, params) //nolint:errcheck

	if captured.Tool != "set_text" {
		t.Errorf("tool = %q, want set_text", captured.Tool)
	}
	if len(captured.NodeIDs) != 1 || captured.NodeIDs[0] != "2:3" {
		t.Errorf("nodeIDs = %v, want [2:3]", captured.NodeIDs)
	}
	if captured.Params["text"] != "hello" {
		t.Errorf("params = %v, want text=hello", captured.Params)
	}
}
