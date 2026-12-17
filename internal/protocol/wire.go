// Package protocol defines the message shapes exchanged on the wire:
// the WebSocket frames between this server and the Figma plugin, and the
// JSON bodies used by the cluster's /rpc forwarding endpoint.
package protocol

// Command travels from the Go server to the Figma plugin over WebSocket.
type Command struct {
	Type      string         `json:"type"`
	RequestID string         `json:"requestId"`
	NodeIDs   []string       `json:"nodeIds,omitempty"`
	Params    map[string]any `json:"params,omitempty"`
}

// Reply travels back from the Figma plugin to the Go server.
type Reply struct {
	Type      string `json:"type"`
	RequestID string `json:"requestId"`
	Data      any    `json:"data,omitempty"`
	Error     string `json:"error,omitempty"`
	// Progress fields arrive between request and reply for long-running commands.
	Progress int    `json:"progress,omitempty"`
	Message  string `json:"message,omitempty"`
}

// ToolCall is the body a follower posts to the leader's /rpc endpoint.
type ToolCall struct {
	Tool    string         `json:"tool"`
	NodeIDs []string       `json:"nodeIds,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
}

// ToolResult is the body the leader's /rpc endpoint answers with.
type ToolResult struct {
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
}

// Role says which side of the leader/follower split this process is on.
type Role int

const (
	RoleUnknown  Role = 0
	RoleLeader   Role = 1
	RoleFollower Role = 2
)
