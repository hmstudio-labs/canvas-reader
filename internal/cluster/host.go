// Package cluster implements the leader/follower split that lets several
// copies of the server share one Figma plugin session: exactly one process
// (the host) owns the plugin's WebSocket, and the others forward their tool
// calls to it over HTTP.
package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"

	"github.com/canvas-reader/mcp/internal/pluginlink"
	"github.com/canvas-reader/mcp/internal/protocol"
	"github.com/canvas-reader/mcp/internal/validate"
)

var hostLogger = log.New(os.Stderr, "[host] ", 0)

// Host is the process that currently owns the plugin connection. It serves
// three HTTP routes on the shared port:
//
//	GET  /ws    — plugin WebSocket (upgraded by pluginlink)
//	GET  /ping  — liveness probe used by the other processes
//	POST /rpc   — JSON endpoint the other processes forward tool calls to
type Host struct {
	ip      string
	port    int
	link    *pluginlink.Conn
	server  *http.Server
	version string
}

// NewHost builds a Host around a fresh plugin link. Start must be called
// to actually claim the port.
func NewHost(ip string, port int, version string) *Host {
	return &Host{
		ip:      ip,
		port:    port,
		link:    pluginlink.NewConn(),
		version: version,
	}
}

// Conn exposes the plugin link so the local Coordinator can dispatch
// through it without a loopback HTTP hop.
func (h *Host) Conn() *pluginlink.Conn {
	return h.link
}

// Start claims ip:port and begins serving. A bind failure (typically
// EADDRINUSE) is returned right away so the caller can conclude that some
// other process already owns the port.
func (h *Host) Start() error {
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", h.ip, h.port))
	if err != nil {
		return err // includes EADDRINUSE
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ping", h.handlePing)
	mux.HandleFunc("/rpc", h.handleRPC)
	mux.HandleFunc("/ws", h.handleWS)

	srv := &http.Server{Handler: mux}
	h.server = srv

	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			hostLogger.Printf("serve error: %v", err)
		}
	}()

	hostLogger.Printf("host ready at %s:%d", h.ip, h.port)
	return nil
}

// Stop releases the port and drops the plugin link.
func (h *Host) Stop() {
	if h.server != nil {
		h.server.Shutdown(context.Background()) //nolint:errcheck
		h.server = nil
	}
	h.link.Close()
}

// handlePing answers the liveness probe with the running version.
func (h *Host) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{
		"status":  "ok",
		"version": h.version,
	}); err != nil {
		hostLogger.Printf("ping encode: %v", err)
	}
}

// handleWS hands the upgrade to the plugin link.
func (h *Host) handleWS(w http.ResponseWriter, r *http.Request) {
	h.link.ServeWS(w, r)
}

// handleRPC runs one forwarded tool call: validate, dispatch to the plugin,
// and report the outcome. Plugin-side problems come back as HTTP 200 with
// an error field; malformed requests are HTTP 400.
func (h *Host) handleRPC(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		h.writeResult(w, http.StatusBadRequest, protocol.ToolResult{Error: "failed to read body"})
		return
	}

	var call protocol.ToolCall
	if err := json.Unmarshal(body, &call); err != nil {
		h.writeResult(w, http.StatusBadRequest, protocol.ToolResult{Error: "invalid JSON"})
		return
	}

	hostLogger.Printf("rpc %s nodeIDs=%v from %s", call.Tool, call.NodeIDs, r.RemoteAddr)

	if problem := validate.Check(call.Tool, call.NodeIDs, call.Params); problem != "" {
		hostLogger.Printf("rpc %s rejected: %s", call.Tool, problem)
		h.writeResult(w, http.StatusBadRequest, protocol.ToolResult{Error: problem})
		return
	}

	reply, err := h.link.Call(r.Context(), call.Tool, call.NodeIDs, call.Params)
	if err != nil {
		hostLogger.Printf("rpc %s dispatch error: %v", call.Tool, err)
		h.writeResult(w, http.StatusOK, protocol.ToolResult{Error: err.Error()})
		return
	}

	if reply.Error != "" {
		hostLogger.Printf("rpc %s plugin error: %s", call.Tool, reply.Error)
		h.writeResult(w, http.StatusOK, protocol.ToolResult{Error: reply.Error})
		return
	}

	h.writeResult(w, http.StatusOK, protocol.ToolResult{Data: reply.Data})
}

func (h *Host) writeResult(w http.ResponseWriter, status int, body protocol.ToolResult) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		hostLogger.Printf("encode rpc response: %v", err)
	}
}
