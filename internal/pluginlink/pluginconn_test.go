package pluginlink

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/canvas-reader/mcp/internal/protocol"
)

// attach opens a fake plugin connection against c and waits until the
// server side of the link is registered.
func attach(t *testing.T, c *Conn) *websocket.Conn {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(c.ServeWS))
	t.Cleanup(srv.Close)

	link, _, err := websocket.Dial(context.Background(), "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { link.Close(websocket.StatusNormalClosure, "") })

	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) && !c.IsConnected() {
		time.Sleep(10 * time.Millisecond)
	}
	if !c.IsConnected() {
		t.Fatal("server never registered the fake plugin session")
	}
	return link
}

func TestNewConn_IsIdle(t *testing.T) {
	c := NewConn()
	if c == nil {
		t.Fatal("NewConn returned nil")
	}
	if c.IsConnected() {
		t.Error("fresh conn should have no plugin attached")
	}
}

func TestNewRequestID_UniqueAndShaped(t *testing.T) {
	c := NewConn()
	first, second := c.newRequestID(), c.newRequestID()
	if first == second {
		t.Error("consecutive request IDs collided")
	}
	if !strings.HasPrefix(first, "call-") {
		t.Errorf("ID %q lacks call- prefix", first)
	}
	if parts := strings.Split(first, "-"); len(parts) != 3 {
		t.Errorf("ID %q should have 3 dash-separated segments", first)
	}
}

func TestMarshalJSON_Idle(t *testing.T) {
	c := NewConn()
	data, err := c.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m["connected"] != false {
		t.Errorf("connected = %v, want false", m["connected"])
	}
	if m["pending"] != float64(0) {
		t.Errorf("pending = %v, want 0", m["pending"])
	}
}

func TestMarshalJSON_Attached(t *testing.T) {
	c := NewConn()
	attach(t, c)
	data, err := c.MarshalJSON()
	if err != nil {
		t.Fatalf("MarshalJSON: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if m["connected"] != true {
		t.Errorf("connected = %v, want true", m["connected"])
	}
}

func TestClose_IdleIsSafe(t *testing.T) {
	NewConn().Close()
}

func TestClose_SettlesInflight(t *testing.T) {
	c := NewConn()
	attach(t, c)

	// Plant an inflight entry by hand so Close's drain can be observed.
	wait := &inflight{reply: make(chan protocol.Reply, 1)}
	wait.timer = time.AfterFunc(10*time.Second, func() {})
	c.mu.Lock()
	c.inflight["planted"] = wait
	c.mu.Unlock()

	c.Close()

	select {
	case _, ok := <-wait.reply:
		if ok {
			t.Error("inflight channel should be closed, not delivered to")
		}
	case <-time.After(500 * time.Millisecond):
		t.Error("Close never settled the planted inflight entry")
	}
}

func TestCall_NoPlugin(t *testing.T) {
	c := NewConn()
	if _, err := c.Call(context.Background(), "get_node", []string{"1:1"}, nil); err == nil {
		t.Error("Call without a plugin session must fail")
	}
}

func TestCall_ContextAlreadyCancelled(t *testing.T) {
	c := NewConn()
	attach(t, c)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := c.Call(ctx, "get_node", []string{"1:1"}, nil); err == nil {
		t.Error("Call with a cancelled context must fail")
	}
}

func TestCall_ReplyRoundTrip(t *testing.T) {
	c := NewConn()
	link := attach(t, c)
	ctx := context.Background()

	// Fake plugin: echo the command back as a successful reply.
	go func() {
		var cmd protocol.Command
		if err := wsjson.Read(ctx, link, &cmd); err != nil {
			return
		}
		wsjson.Write(ctx, link, protocol.Reply{
			RequestID: cmd.RequestID,
			Type:      cmd.Type,
			Data:      map[string]any{"id": "1:1", "name": "Frame 1"},
		}) //nolint:errcheck
	}()

	reply, err := c.Call(ctx, "get_node", []string{"1:1"}, nil)
	if err != nil {
		t.Fatalf("Call: %v", err)
	}
	if reply.Data == nil {
		t.Error("reply data missing")
	}
}

func TestCall_PluginReportsError(t *testing.T) {
	c := NewConn()
	link := attach(t, c)
	ctx := context.Background()

	go func() {
		var cmd protocol.Command
		if err := wsjson.Read(ctx, link, &cmd); err != nil {
			return
		}
		wsjson.Write(ctx, link, protocol.Reply{
			RequestID: cmd.RequestID,
			Error:     "node not found",
		}) //nolint:errcheck
	}()

	reply, err := c.Call(ctx, "get_node", []string{"9:9"}, nil)
	if err != nil {
		t.Fatalf("transport error: %v", err)
	}
	if reply.Error == "" {
		t.Error("expected the plugin's error field to come through")
	}
}

func TestCall_GivesUpWhenSilent(t *testing.T) {
	c := NewConn()
	attach(t, c)
	// No reply ever arrives; a tiny context forces the give-up path
	// instead of waiting out the full 30s deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	if _, err := c.Call(ctx, "get_node", []string{"1:1"}, nil); err == nil {
		t.Error("expected a timeout error from a silent plugin")
	}
}

func TestIsConnected_Lifecycle(t *testing.T) {
	c := NewConn()
	if c.IsConnected() {
		t.Error("should not report connected before any session")
	}
	attach(t, c)
	if !c.IsConnected() {
		t.Error("should report connected after attach")
	}
}
