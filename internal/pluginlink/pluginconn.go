// Package pluginlink owns the WebSocket channel to the Figma plugin:
// upgrading connections, correlating replies with in-flight calls, and
// enforcing per-call timeouts.
package pluginlink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/canvas-reader/mcp/internal/protocol"
)

var logger = log.New(os.Stderr, "[plugin] ", 0)

// Standard timeout applied to every call unless the command is listed in
// callTimeout.
const defaultTimeout = 30 * time.Second

// Timeout for get_document specifically — dumping a large page can easily
// exceed the default window.
const documentTimeout = 60 * time.Second

// Maximum WebSocket frame we accept. Figma pages with thousands of nodes
// produce replies far beyond coder/websocket's 32 KiB default, which would
// otherwise kill the connection mid-read.
const readLimit = 100 * 1024 * 1024

// inflight tracks one outstanding call: where its reply should be delivered
// and when to give up waiting.
type inflight struct {
	reply chan protocol.Reply
	timer *time.Timer
	once  sync.Once // makes close/send race between timeout and pump harmless
}

// Conn is the single live WebSocket to the plugin. Requests are tagged with
// unique IDs; the pump goroutine demultiplexes replies back to their callers.
// A new incoming connection always evicts the previous one.
type Conn struct {
	mu      sync.RWMutex
	wmu     sync.Mutex // coder/websocket forbids concurrent writers
	link    *websocket.Conn
	inflight map[string]*inflight
	serial  atomic.Int64
}

// NewConn returns an empty Conn with no plugin attached.
func NewConn() *Conn {
	return &Conn{
		inflight: make(map[string]*inflight),
	}
}

// ServeWS upgrades an HTTP request to the plugin's WebSocket. Connecting
// while another plugin session is attached closes the old session in favour
// of the new one.
func (c *Conn) ServeWS(w http.ResponseWriter, r *http.Request) {
	link, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // the plugin originates from Figma's sandbox
	})
	if err != nil {
		logger.Printf("upgrade failed: %v", err)
		return
	}

	link.SetReadLimit(readLimit)

	c.mu.Lock()
	hadSession := c.link != nil
	if hadSession {
		if err := c.link.Close(websocket.StatusNormalClosure, "superseded by a newer plugin session"); err != nil {
			logger.Printf("closing superseded session: %v", err)
		}
	}
	c.link = link
	c.mu.Unlock()

	if hadSession {
		logger.Printf("plugin attached from %s (previous session replaced)", r.RemoteAddr)
	} else {
		logger.Printf("plugin attached from %s", r.RemoteAddr)
	}
	go c.pump(link)
}

// pump reads frames until the link dies, routing each to whoever is waiting.
func (c *Conn) pump(link *websocket.Conn) {
	defer func() {
		c.mu.Lock()
		if c.link == link {
			c.link = nil
		}
		c.mu.Unlock()
		logger.Printf("plugin detached")
	}()

	ctx := context.Background()
	for {
		var reply protocol.Reply
		if err := wsjson.Read(ctx, link, &reply); err != nil {
			if !errors.Is(err, context.Canceled) {
				logger.Printf("read failed: %v", err)
			}
			return
		}

		// Progress frames only push the deadline back; they never settle a call.
		if reply.Progress > 0 && reply.RequestID != "" {
			c.mu.RLock()
			wait, ok := c.inflight[reply.RequestID]
			c.mu.RUnlock()
			if ok {
				wait.timer.Stop()
				wait.timer.Reset(documentTimeout)
				logger.Printf("progress %s: %d%% %s", reply.RequestID, reply.Progress, reply.Message)
			} else {
				logger.Printf("progress %s: %d%% %s (no inflight call — settled or expired)", reply.RequestID, reply.Progress, reply.Message)
			}
			continue
		}

		if reply.RequestID == "" {
			logger.Printf("dropping frame with empty requestId")
			continue
		}

		c.mu.Lock()
		wait, ok := c.inflight[reply.RequestID]
		if ok {
			delete(c.inflight, reply.RequestID)
		}
		c.mu.Unlock()

		if !ok {
			logger.Printf("reply %s has no inflight call (expired?)", reply.RequestID)
			continue
		}
		if reply.Error != "" {
			logger.Printf("← %s failed: %s", reply.RequestID, reply.Error)
		} else {
			logger.Printf("← %s done", reply.RequestID)
		}
		wait.timer.Stop()
		wait.once.Do(func() { wait.reply <- reply })
	}
}

// Call issues one command to the plugin and blocks until its reply, the
// per-call timeout, or ctx cancellation.
func (c *Conn) Call(ctx context.Context, command string, nodeIDs []string, params map[string]any) (protocol.Reply, error) {
	c.mu.RLock()
	link := c.link
	c.mu.RUnlock()

	if link == nil {
		return protocol.Reply{}, errors.New("plugin connection not available")
	}

	id := c.newRequestID()
	cmd := protocol.Command{
		Type:      command,
		RequestID: id,
		NodeIDs:   nodeIDs,
		Params:    params,
	}

	wait := &inflight{reply: make(chan protocol.Reply, 1)}

	// get_document gets extra headroom; progress frames keep resetting it.
	timeout := defaultTimeout
	if command == "get_document" {
		timeout = documentTimeout
	}
	wait.timer = time.AfterFunc(timeout, func() {
		logger.Printf("→ %s %s exceeded %s deadline", id, command, timeout)
		c.mu.Lock()
		delete(c.inflight, id)
		c.mu.Unlock()
		wait.once.Do(func() { close(wait.reply) })
	})

	// Register before writing so a fast reply can never outrun registration.
	c.mu.Lock()
	c.inflight[id] = wait
	c.mu.Unlock()

	logger.Printf("→ %s %s nodeIDs=%v params=%v", id, command, nodeIDs, params)
	started := time.Now()

	c.wmu.Lock()
	writeErr := wsjson.Write(ctx, link, cmd)
	c.wmu.Unlock()
	if writeErr != nil {
		wait.timer.Stop()
		c.mu.Lock()
		delete(c.inflight, id)
		c.mu.Unlock()
		logger.Printf("→ %s %s write failed: %v", id, command, writeErr)
		return protocol.Reply{}, fmt.Errorf("send: %w", writeErr)
	}

	select {
	case reply, ok := <-wait.reply:
		if !ok {
			return protocol.Reply{}, errors.New("request timed out")
		}
		logger.Printf("→ %s %s settled in %dms", id, command, time.Since(started).Milliseconds())
		return reply, nil
	case <-ctx.Done():
		wait.timer.Stop()
		c.mu.Lock()
		delete(c.inflight, id)
		c.mu.Unlock()
		logger.Printf("→ %s %s abandoned: %v", id, command, ctx.Err())
		return protocol.Reply{}, ctx.Err()
	}
}

// Close tears down the link and settles every inflight call as failed.
func (c *Conn) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()

	for id, wait := range c.inflight {
		wait.timer.Stop()
		wait.once.Do(func() { close(wait.reply) })
		delete(c.inflight, id)
	}

	if c.link != nil {
		if err := c.link.Close(websocket.StatusNormalClosure, "server shutting down"); err != nil {
			logger.Printf("close failed: %v", err)
		}
		c.link = nil
	}
}

// newRequestID mints IDs of the form call-<unix-millis>-<serial>. The plugin
// echoes the ID back verbatim, so only uniqueness matters.
func (c *Conn) newRequestID() string {
	n := c.serial.Add(1)
	return "call-" + strconv.FormatInt(time.Now().UnixMilli(), 10) + "-" + strconv.FormatInt(n, 10)
}

// IsConnected reports whether a plugin session is currently attached.
func (c *Conn) IsConnected() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.link != nil
}

// MarshalJSON keeps conn objects small when they end up in debug logs.
func (c *Conn) MarshalJSON() ([]byte, error) {
	c.mu.RLock()
	attached := c.link != nil
	waiting := len(c.inflight)
	c.mu.RUnlock()
	return json.Marshal(map[string]any{
		"connected": attached,
		"pending":   waiting,
	})
}
