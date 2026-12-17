package cluster

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// ── RoleName ─────────────────────────────────────────────────────────────────

func TestCoordinatorRoleNames(t *testing.T) {
	cases := []struct {
		role protocol.Role
		want string
	}{
		{protocol.RoleUnknown, "UNKNOWN"},
		{protocol.RoleLeader, "LEADER"},
		{protocol.RoleFollower, "FOLLOWER"},
	}
	for _, c := range cases {
		co := &Coordinator{role: c.role}
		if got := co.RoleName(); got != c.want {
			t.Errorf("RoleName(%v) = %q, want %q", c.role, got, c.want)
		}
	}
}

// ── construction ─────────────────────────────────────────────────────────────

func TestNewCoordinator_StartsUnknown(t *testing.T) {
	co := NewCoordinator("127.0.0.1", 19940, "test")
	if co.Role() != protocol.RoleUnknown {
		t.Errorf("fresh coordinator role = %v, want UNKNOWN", co.Role())
	}
}

// ── AcquireLeadership ────────────────────────────────────────────────────────

func TestAcquireLeadership_BindsAndWins(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")
	t.Cleanup(co.Stop)

	if err := co.AcquireLeadership(); err != nil {
		t.Fatalf("AcquireLeadership: %v", err)
	}
	if co.Role() != protocol.RoleLeader {
		t.Errorf("role = %v, want LEADER", co.Role())
	}
}

func TestAcquireLeadership_PortOccupied(t *testing.T) {
	port := freePort(t)

	first := NewCoordinator("127.0.0.1", port, "test")
	if err := first.AcquireLeadership(); err != nil {
		t.Fatalf("first AcquireLeadership: %v", err)
	}
	t.Cleanup(first.Stop)

	second := NewCoordinator("127.0.0.1", port, "test")
	if err := second.AcquireLeadership(); err == nil {
		second.Stop()
		t.Error("AcquireLeadership on an occupied port should fail")
	}
}

func TestAcquireLeadership_Idempotent(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")
	t.Cleanup(co.Stop)

	if err := co.AcquireLeadership(); err != nil {
		t.Fatalf("first AcquireLeadership: %v", err)
	}
	if err := co.AcquireLeadership(); err != nil {
		t.Fatalf("repeat AcquireLeadership: %v", err)
	}
}

// ── FollowLeadership ─────────────────────────────────────────────────────────

func TestFollowLeadership(t *testing.T) {
	co := NewCoordinator("127.0.0.1", 19940, "test")
	co.FollowLeadership()
	if co.Role() != protocol.RoleFollower {
		t.Errorf("role = %v, want FOLLOWER", co.Role())
	}
}

func TestFollowLeadership_Idempotent(t *testing.T) {
	co := NewCoordinator("127.0.0.1", 19940, "test")
	co.FollowLeadership()
	co.FollowLeadership() // must not panic or flip state
	if co.Role() != protocol.RoleFollower {
		t.Errorf("role = %v, want FOLLOWER", co.Role())
	}
}

func TestFollowLeadership_ReleasesPort(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")

	if err := co.AcquireLeadership(); err != nil {
		t.Fatalf("AcquireLeadership: %v", err)
	}
	co.FollowLeadership()
	if co.Role() != protocol.RoleFollower {
		t.Errorf("role = %v, want FOLLOWER", co.Role())
	}

	time.Sleep(20 * time.Millisecond) // OS socket release

	// The port must be claimable again after standing down.
	next := NewCoordinator("127.0.0.1", port, "test")
	if err := next.AcquireLeadership(); err != nil {
		t.Fatalf("port should be free after standing down: %v", err)
	}
	next.Stop()
}

// ── Stop ─────────────────────────────────────────────────────────────────────

func TestStop_ResetsRole(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")

	if err := co.AcquireLeadership(); err != nil {
		t.Fatalf("AcquireLeadership: %v", err)
	}
	co.Stop()
	if co.Role() != protocol.RoleUnknown {
		t.Errorf("role after Stop = %v, want UNKNOWN", co.Role())
	}
}

func TestStop_Idempotent(t *testing.T) {
	co := NewCoordinator("127.0.0.1", 19940, "test")
	co.Stop()
	co.Stop() // must not panic
}

// ── Dispatch: node ID normalisation ──────────────────────────────────────────

// TestDispatch_NormalizesIDs checks that hyphen-format node IDs — in the
// nodeIds list and in the nodeId/parentId params — are rewritten to colon
// format before the call leaves the process.
func TestDispatch_NormalizesIDs(t *testing.T) {
	var captured protocol.ToolCall

	// Fake host: record what actually arrives on the wire.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&captured) //nolint:errcheck
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(protocol.ToolResult{Data: "ok"}) //nolint:errcheck
	}))
	t.Cleanup(srv.Close)

	co := &Coordinator{
		role:  protocol.RoleFollower,
		proxy: NewRemoteProxy(srv.URL),
	}

	params := map[string]any{
		"nodeId":   "100-200", // hyphen format
		"parentId": "300-400", // hyphen format
	}
	co.Dispatch(context.Background(), "clone_node", []string{"1-1", "2-2"}, params) //nolint:errcheck

	for _, id := range captured.NodeIDs {
		if id == "1-1" || id == "2-2" {
			t.Errorf("nodeID %q left the process unnormalised", id)
		}
	}
	if v, _ := captured.Params["nodeId"].(string); v == "100-200" {
		t.Error("params.nodeId was not normalised")
	}
	if v, _ := captured.Params["parentId"].(string); v == "300-400" {
		t.Error("params.parentId was not normalised")
	}
}
