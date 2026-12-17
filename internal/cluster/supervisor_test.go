package cluster

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// ── check: leader does nothing ───────────────────────────────────────────────

func TestCheck_LeaderHoldsSteady(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")
	if err := co.AcquireLeadership(); err != nil {
		t.Fatalf("AcquireLeadership: %v", err)
	}
	t.Cleanup(co.Stop)

	s := NewSupervisor("127.0.0.1", port, co)
	if err := s.check(context.Background()); err != nil {
		t.Errorf("check as LEADER: %v", err)
	}
	if co.Role() != protocol.RoleLeader {
		t.Errorf("role = %v after check, want LEADER", co.Role())
	}
}

// ── check: follower with a healthy host stays put ────────────────────────────

func TestCheck_FollowerHealthyHost(t *testing.T) {
	// Stand-in host that answers /ping.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	tcpAddr, ok := srv.Listener.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener addr type: %T", srv.Listener.Addr())
	}
	port := tcpAddr.Port

	co := NewCoordinator("127.0.0.1", port, "test")
	co.FollowLeadership()

	s := NewSupervisor("127.0.0.1", port, co)
	if err := s.check(context.Background()); err != nil {
		t.Errorf("check: %v", err)
	}
	if co.Role() != protocol.RoleFollower {
		t.Errorf("role = %v, want FOLLOWER while the host is healthy", co.Role())
	}
}

// ── check: follower with a dead host takes over ──────────────────────────────

func TestCheck_FollowerDeadHost_TakesOver(t *testing.T) {
	port := freePort(t)

	co := NewCoordinator("127.0.0.1", port, "test")
	co.FollowLeadership()
	t.Cleanup(co.Stop)

	s := NewSupervisor("127.0.0.1", port, co)
	if err := s.check(context.Background()); err != nil {
		t.Errorf("check: %v", err)
	}
	// check runs synchronously, so the takeover has finished by the time it returns.
	if co.Role() != protocol.RoleLeader {
		t.Errorf("role = %v, want LEADER after the host died", co.Role())
	}
}

// ── check: unknown role elects ───────────────────────────────────────────────

func TestCheck_UnknownElects(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")
	t.Cleanup(co.Stop)

	s := NewSupervisor("127.0.0.1", port, co)
	if err := s.check(context.Background()); err != nil {
		t.Errorf("check: %v", err)
	}
	// The port is free, so the coordinator should have claimed leadership.
	if co.Role() != protocol.RoleLeader {
		t.Errorf("role = %v, want LEADER", co.Role())
	}
}

// ── Start / Stop ─────────────────────────────────────────────────────────────

func TestSupervisorStartStop(t *testing.T) {
	port := freePort(t)
	co := NewCoordinator("127.0.0.1", port, "test")
	t.Cleanup(co.Stop)

	s := NewSupervisor("127.0.0.1", port, co)
	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start: %v", err)
	}

	// Start must have settled a role.
	time.Sleep(50 * time.Millisecond)
	if co.Role() == protocol.RoleUnknown {
		t.Error("coordinator should have a role after Start")
	}

	s.Stop() // must not panic
}

// ── concurrency: two coordinators race for one port ──────────────────────────

// TestSupervisor_RaceForLeadership starts two supervised coordinators on the
// same port together and requires exactly one leader and one follower.
func TestSupervisor_RaceForLeadership(t *testing.T) {
	port := freePort(t)

	c1 := NewCoordinator("127.0.0.1", port, "test")
	c2 := NewCoordinator("127.0.0.1", port, "test")
	t.Cleanup(c1.Stop)
	t.Cleanup(c2.Stop)

	s1 := NewSupervisor("127.0.0.1", port, c1)
	s2 := NewSupervisor("127.0.0.1", port, c2)
	t.Cleanup(s1.Stop)
	t.Cleanup(s2.Stop)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); s1.Start(context.Background()) }() //nolint:errcheck
	go func() { defer wg.Done(); s2.Start(context.Background()) }() //nolint:errcheck
	wg.Wait()

	// Give the watcher a tick to resolve anyone still unknown.
	time.Sleep(200 * time.Millisecond)

	leaders, followers := 0, 0
	for _, co := range []*Coordinator{c1, c2} {
		switch co.Role() {
		case protocol.RoleLeader:
			leaders++
		case protocol.RoleFollower:
			followers++
		}
	}
	if leaders != 1 {
		t.Errorf("expected 1 leader, got %d (c1=%s c2=%s)", leaders, c1.RoleName(), c2.RoleName())
	}
	if followers != 1 {
		t.Errorf("expected 1 follower, got %d (c1=%s c2=%s)", followers, c1.RoleName(), c2.RoleName())
	}
}

// ── concurrency: several followers race for a vacated port ───────────────────

// TestSupervisor_TakeoverRace kills a real host and lets several followers
// check() at once; exactly one of them must end up holding the port.
func TestSupervisor_TakeoverRace(t *testing.T) {
	port := freePort(t)

	// A real host so the followers have something to probe at first.
	hostCoord := NewCoordinator("127.0.0.1", port, "test")
	if err := hostCoord.AcquireLeadership(); err != nil {
		t.Fatalf("AcquireLeadership: %v", err)
	}

	const n = 3
	coords := make([]*Coordinator, n)
	sups := make([]*Supervisor, n)
	for i := range coords {
		coords[i] = NewCoordinator("127.0.0.1", port, "test")
		coords[i].FollowLeadership()
		sups[i] = NewSupervisor("127.0.0.1", port, coords[i])
		t.Cleanup(coords[i].Stop)
	}

	// Kill the host — the port is up for grabs.
	hostCoord.Stop()

	var wg sync.WaitGroup
	ctx := context.Background()
	for _, s := range sups {
		wg.Add(1)
		s := s
		go func() { defer wg.Done(); s.check(ctx) }() //nolint:errcheck
	}
	wg.Wait()

	newLeaders := 0
	for _, co := range coords {
		if co.Role() == protocol.RoleLeader {
			newLeaders++
		}
	}
	if newLeaders != 1 {
		t.Errorf("expected exactly 1 takeover winner, got %d", newLeaders)
	}
}
