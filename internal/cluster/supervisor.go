package cluster

import (
	"context"
	"log"
	"math/rand"
	"os"
	"strconv"
	"time"

	"github.com/canvas-reader/mcp/internal/protocol"
)

var supervisorLogger = log.New(os.Stderr, "[cluster] ", 0)

// Election rhythm: each watch tick waits a jittered interval drawn from
// this range before re-checking leader health. The jitter keeps a crowd of
// followers from polling (and taking over) in lockstep.
const (
	jitterFloorMs int = 2500
	jitterSpanMs  int = 2500
)

// Supervisor drives role selection: it decides the initial role at startup
// and keeps watching leader health afterwards so a follower can take over
// if the leader disappears.
type Supervisor struct {
	port  int
	coord *Coordinator
	probe *RemoteProxy // reused across ticks so HTTP connections get pooled
	cancel context.CancelFunc
}

// NewSupervisor supervises coord on the given ip/port.
func NewSupervisor(ip string, port int, coord *Coordinator) *Supervisor {
	return &Supervisor{
		port:  port,
		coord: coord,
		probe: NewRemoteProxy("http://" + ip + ":" + strconv.Itoa(port)),
	}
}

// Start performs the initial election and spawns the health watcher.
func (s *Supervisor) Start(ctx context.Context) error {
	if err := s.elect(ctx); err != nil {
		return err
	}

	watchCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	go s.watch(watchCtx)
	return nil
}

// Stop ends the health watcher.
func (s *Supervisor) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
}

// elect settles the initial role. Binding the port is tried first; only if
// that fails does it probe for an existing healthy host.
func (s *Supervisor) elect(ctx context.Context) error {
	if err := s.coord.AcquireLeadership(); err == nil {
		return nil
	}

	// Port occupied — see whether whoever holds it is actually alive.
	if s.probe.Probe(ctx) {
		s.coord.FollowLeadership()
		return nil
	}

	// Occupied but silent: possibly a startup race. The watcher retries.
	supervisorLogger.Printf("port %d is occupied but nobody answered the probe — retrying", s.port)
	return nil
}

// watch loops until the context dies, re-checking the role after a jittered
// wait. Followers monitor the host; leaders have nothing to watch for.
func (s *Supervisor) watch(ctx context.Context) {
	for {
		wait := time.Duration(jitterFloorMs+rand.Intn(jitterSpanMs)) * time.Millisecond
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return
		}

		if err := s.check(ctx); err != nil {
			supervisorLogger.Printf("health check failed: %v", err)
		}
	}
}

// check runs one round of role maintenance.
func (s *Supervisor) check(ctx context.Context) error {
	switch s.coord.Role() {
	case protocol.RoleFollower:
		if !s.probe.Probe(ctx) {
			supervisorLogger.Printf("no reply from current leader on port %d — attempting to take over", s.port)
			if err := s.coord.AcquireLeadership(); err != nil {
				supervisorLogger.Printf("takeover attempt failed: %v", err)
			}
		}
	case protocol.RoleUnknown:
		return s.elect(ctx)
	case protocol.RoleLeader:
		// We hold the port; nothing to check.
	}
	return nil
}
