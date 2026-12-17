package cluster

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/canvas-reader/mcp/internal/protocol"
	"github.com/canvas-reader/mcp/internal/validate"
)

var coordLogger = log.New(os.Stderr, "[role] ", 0)

// Coordinator tracks which role this process plays and routes every tool
// call accordingly: locally through the host's plugin link when we are the
// leader, or through the RemoteProxy when we are a follower.
type Coordinator struct {
	mu      sync.RWMutex
	role    protocol.Role
	ip      string
	port    int
	host    *Host
	proxy   *RemoteProxy
	version string
}

// NewCoordinator builds a coordinator in the unknown role. The proxy points
// at the shared port, since that is where whoever wins the election will
// end up serving.
func NewCoordinator(ip string, port int, version string) *Coordinator {
	return &Coordinator{
		ip:      ip,
		port:    port,
		role:    protocol.RoleUnknown,
		version: version,
		proxy:   NewRemoteProxy(fmt.Sprintf("http://%s:%d", ip, port)),
	}
}

// Role returns the current role.
func (c *Coordinator) Role() protocol.Role {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.role
}

// RoleName renders the role for logs and startup output.
func (c *Coordinator) RoleName() string {
	switch c.Role() {
	case protocol.RoleLeader:
		return "LEADER"
	case protocol.RoleFollower:
		return "FOLLOWER"
	default:
		return "UNKNOWN"
	}
}

// Dispatch routes one tool call to the right backend, normalising
// hyphen-format node IDs (an LLM habit) along the way.
func (c *Coordinator) Dispatch(ctx context.Context, tool string, nodeIDs []string, params map[string]any) (protocol.Reply, error) {
	c.mu.RLock()
	role := c.role
	host := c.host
	c.mu.RUnlock()

	for i, id := range nodeIDs {
		nodeIDs[i] = validate.NormalizeID(id)
	}
	for _, key := range []string{"nodeId", "parentId"} {
		if v, ok := params[key].(string); ok {
			params[key] = validate.NormalizeID(v)
		}
	}

	coordLogger.Printf("tool=%s role=%s nodeIDs=%v", tool, c.RoleName(), nodeIDs)

	if role == protocol.RoleLeader && host != nil {
		return host.Conn().Call(ctx, tool, nodeIDs, params)
	}
	return c.proxy.Forward(ctx, tool, nodeIDs, params)
}

// AcquireLeadership binds the shared port and switches this process to
// leader. An error means the port was busy (another host owns it).
func (c *Coordinator) AcquireLeadership() error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.role == protocol.RoleLeader {
		return nil
	}

	host := NewHost(c.ip, c.port, c.version)
	if err := host.Start(); err != nil {
		return err
	}

	c.host = host
	c.role = protocol.RoleLeader
	coordLogger.Printf("leadership acquired — serving plugin bridge at %s:%d", c.ip, c.port)
	return nil
}

// FollowLeadership switches this process to follower, releasing the port
// first if we were holding it.
func (c *Coordinator) FollowLeadership() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.role == protocol.RoleFollower {
		return
	}

	wasLeader := false
	if c.host != nil {
		c.host.Stop()
		c.host = nil
		wasLeader = true
	}

	c.role = protocol.RoleFollower
	if wasLeader {
		coordLogger.Printf("standing down as leader — following %s:%d", c.ip, c.port)
	} else {
		coordLogger.Printf("following the host at %s:%d", c.ip, c.port)
	}
}

// Stop releases everything regardless of role.
func (c *Coordinator) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.host != nil {
		c.host.Stop()
		c.host = nil
	}
	c.role = protocol.RoleUnknown
}
