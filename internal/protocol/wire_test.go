package protocol

import (
	"encoding/json"
	"testing"
)

func TestCommandJSONRoundTrip(t *testing.T) {
	cmd := Command{
		Type:      "get_node",
		RequestID: "call-1700000000000-1",
		NodeIDs:   []string{"1:1", "2:2"},
		Params:    map[string]interface{}{"depth": float64(2)},
	}
	b, err := json.Marshal(cmd)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got Command
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Type != cmd.Type || got.RequestID != cmd.RequestID {
		t.Errorf("round-trip mismatch: got %+v", got)
	}
	if len(got.NodeIDs) != 2 || got.NodeIDs[0] != "1:1" {
		t.Errorf("NodeIDs mismatch: got %v", got.NodeIDs)
	}
}

func TestCommandOmitsEmptyFields(t *testing.T) {
	cmd := Command{Type: "get_document", RequestID: "call-1"}
	b, err := json.Marshal(cmd)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !contains(s, `"type"`) || !contains(s, `"requestId"`) {
		t.Errorf("type/requestId must always be present, got: %s", s)
	}
	if contains(s, `"nodeIds"`) {
		t.Errorf("expected 'nodeIds' to be omitted, got: %s", s)
	}
	if contains(s, `"params"`) {
		t.Errorf("expected 'params' to be omitted, got: %s", s)
	}
}

func TestReplyOmitsEmptyFields(t *testing.T) {
	reply := Reply{Type: "ping", RequestID: "r1"}
	b, err := json.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if contains(s, `"data"`) {
		t.Errorf("expected 'data' to be omitted, got: %s", s)
	}
	if contains(s, `"error"`) {
		t.Errorf("expected 'error' to be omitted, got: %s", s)
	}
	if contains(s, `"progress"`) {
		t.Errorf("expected 'progress' to be omitted, got: %s", s)
	}
}

func TestReplyWithError(t *testing.T) {
	reply := Reply{RequestID: "r1", Error: "node not found"}
	b, _ := json.Marshal(reply)
	var got Reply
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Error != "node not found" {
		t.Errorf("error field mismatch: %q", got.Error)
	}
}

func TestReplyProgress(t *testing.T) {
	reply := Reply{RequestID: "r1", Progress: 50, Message: "halfway"}
	b, _ := json.Marshal(reply)
	var got Reply
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Progress != 50 || got.Message != "halfway" {
		t.Errorf("progress mismatch: %+v", got)
	}
}

func TestToolCallJSONRoundTrip(t *testing.T) {
	call := ToolCall{
		Tool:    "move_nodes",
		NodeIDs: []string{"1:1"},
		Params:  map[string]interface{}{"x": float64(10)},
	}
	b, _ := json.Marshal(call)
	var got ToolCall
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Tool != call.Tool || len(got.NodeIDs) != 1 {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

func TestToolResultJSONRoundTrip(t *testing.T) {
	res := ToolResult{Data: map[string]interface{}{"id": "1:1"}, Error: ""}
	b, _ := json.Marshal(res)
	var got ToolResult
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Error != "" {
		t.Errorf("expected empty error, got %q", got.Error)
	}
	if got.Data == nil {
		t.Error("expected data to survive round trip")
	}
}

func TestRoleConstants(t *testing.T) {
	if RoleUnknown != 0 || RoleLeader != 1 || RoleFollower != 2 {
		t.Errorf("role values changed: unknown=%d leader=%d follower=%d", RoleUnknown, RoleLeader, RoleFollower)
	}
	if RoleUnknown == RoleLeader || RoleLeader == RoleFollower || RoleUnknown == RoleFollower {
		t.Error("role constants must be distinct")
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
