package cluster

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// ── handlePing ───────────────────────────────────────────────────────────────

func TestHostPing_ReportsVersion(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "v1.2.3")

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	rec := httptest.NewRecorder()
	h.handlePing(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode ping body: %v", err)
	}
	if body["status"] != "ok" {
		t.Errorf("status = %q, want ok", body["status"])
	}
	if body["version"] != "v1.2.3" {
		t.Errorf("version = %q, want v1.2.3", body["version"])
	}
}

func TestHostPing_RejectsNonGet(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "")
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		rec := httptest.NewRecorder()
		h.handlePing(rec, httptest.NewRequest(method, "/ping", nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s /ping: status = %d, want 405", method, rec.Code)
		}
	}
}

// ── handleRPC ────────────────────────────────────────────────────────────────

func TestHostRPC_RejectsNonPost(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "")
	rec := httptest.NewRecorder()
	h.handleRPC(rec, httptest.NewRequest(http.MethodGet, "/rpc", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
}

func TestHostRPC_RejectsMalformedBody(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "")
	rec := httptest.NewRecorder()
	h.handleRPC(rec, httptest.NewRequest(http.MethodPost, "/rpc", bytes.NewBufferString("{bad json}")))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	var result protocol.ToolResult
	json.Unmarshal(rec.Body.Bytes(), &result) //nolint:errcheck
	if result.Error == "" {
		t.Error("expected an error message in the body")
	}
}

func TestHostRPC_RejectsInvalidArguments(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "")

	// get_node whose nodeId fails the format rule must be refused.
	body, _ := json.Marshal(protocol.ToolCall{
		Tool:    "get_node",
		NodeIDs: []string{"4029-12345"},
	})
	rec := httptest.NewRecorder()
	h.handleRPC(rec, httptest.NewRequest(http.MethodPost, "/rpc", bytes.NewReader(body)))

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
	var result protocol.ToolResult
	json.Unmarshal(rec.Body.Bytes(), &result) //nolint:errcheck
	if result.Error == "" {
		t.Error("expected a validation error in the body")
	}
}

func TestHostRPC_WithoutPlugin(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "")

	// get_document needs no arguments, so the call passes validation and
	// lands on the plugin link — which has no plugin attached.
	body, _ := json.Marshal(protocol.ToolCall{Tool: "get_document"})
	rec := httptest.NewRecorder()
	h.handleRPC(rec, httptest.NewRequest(http.MethodPost, "/rpc", bytes.NewReader(body)))

	// Dispatch failures are reported as 200 + error field, not 5xx.
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	var result protocol.ToolResult
	json.Unmarshal(rec.Body.Bytes(), &result) //nolint:errcheck
	if result.Error == "" {
		t.Error("expected the dispatch failure to surface in the body")
	}
}

// ── Start / Stop ─────────────────────────────────────────────────────────────

func TestHostStart_ClaimsPort(t *testing.T) {
	port := freePort(t)
	h := NewHost("127.0.0.1", port, "")

	if err := h.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(h.Stop)

	// A second host must not be able to claim the same port.
	h2 := NewHost("127.0.0.1", port, "")
	if err := h2.Start(); err == nil {
		h2.Stop()
		t.Error("second Start on a bound port should fail")
	}
}

func TestHostStop_ReleasesPort(t *testing.T) {
	port := freePort(t)
	h := NewHost("127.0.0.1", port, "")
	if err := h.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	h.Stop()

	time.Sleep(20 * time.Millisecond) // let the OS release the socket

	h2 := NewHost("127.0.0.1", port, "")
	if err := h2.Start(); err != nil {
		t.Fatalf("port should be rebindable after Stop: %v", err)
	}
	h2.Stop()
}

func TestHostStop_Idempotent(t *testing.T) {
	h := NewHost("127.0.0.1", 0, "")
	h.Stop()
	h.Stop() // must not panic even if never started
}

// ── /ping over a real listener ───────────────────────────────────────────────

func TestHostPing_ProbedByRemoteProxy(t *testing.T) {
	port := freePort(t)
	h := NewHost("127.0.0.1", port, "probe-ver")
	if err := h.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(h.Stop)

	probe := NewRemoteProxy("http://127.0.0.1:" + strconv.Itoa(port))
	if !probe.Probe(t.Context()) {
		t.Error("probe against a running host should succeed")
	}
}
