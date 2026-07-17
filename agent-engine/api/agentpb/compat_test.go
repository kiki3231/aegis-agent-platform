package agentpb

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// 固定字段号：防止破坏向前/向后兼容的重编号。
func TestAgentRequestFieldNumbersStable(t *testing.T) {
	want := map[protoreflect.Name]protoreflect.FieldNumber{
		"session_id":      1,
		"agent_id":        2,
		"agent_version":   3,
		"user_message":    4,
		"definition":      5,
		"history":         6,
		"trace_id":        7,
		"request_id":      8,
		"run_id":          9,
		"resume_from_seq": 10,
	}
	md := (&AgentRequest{}).ProtoReflect().Descriptor()
	for name, num := range want {
		fd := md.Fields().ByName(name)
		if fd == nil {
			t.Fatalf("missing field %s", name)
		}
		if fd.Number() != num {
			t.Fatalf("field %s: got number %d want %d", name, fd.Number(), num)
		}
	}
}

func TestAgentEventFieldNumbersStable(t *testing.T) {
	want := map[protoreflect.Name]protoreflect.FieldNumber{
		"session_id":   1,
		"type":         2,
		"data":         3,
		"timestamp_ms": 4,
		"agent_name":   5,
		"event_seq":    6,
		"run_id":       7,
		"run_status":   8,
	}
	md := (&AgentEvent{}).ProtoReflect().Descriptor()
	for name, num := range want {
		fd := md.Fields().ByName(name)
		if fd == nil {
			t.Fatalf("missing field %s", name)
		}
		if fd.Number() != num {
			t.Fatalf("field %s: got number %d want %d", name, fd.Number(), num)
		}
	}
}

func TestRunStatusEnumValues(t *testing.T) {
	cases := map[RunStatus]int32{
		RunStatus_PENDING:         1,
		RunStatus_RUNNING:         2,
		RunStatus_WAITING_CONFIRM: 3,
		RunStatus_SUCCEEDED:       4,
		RunStatus_FAILED:          5,
		RunStatus_CANCELLED:       6,
		RunStatus_RECOVERING:      7,
	}
	for s, n := range cases {
		if int32(s) != n {
			t.Fatalf("%v = %d want %d", s, s, n)
		}
	}
}

// 旧客户端（不含新字段）序列化的请求，新服务端仍可解出核心字段。
func TestOldRequestBytesForwardCompatible(t *testing.T) {
	old := &AgentRequest{
		SessionId:   "s1",
		AgentId:     "42",
		UserMessage: "hi",
		TraceId:     "t1",
	}
	b, err := proto.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	var neu AgentRequest
	if err := proto.Unmarshal(b, &neu); err != nil {
		t.Fatal(err)
	}
	if neu.GetSessionId() != "s1" || neu.GetUserMessage() != "hi" {
		t.Fatalf("core fields lost: %+v", &neu)
	}
	if neu.GetRequestId() != "" || neu.GetResumeFromSeq() != 0 {
		t.Fatalf("unexpected defaults: request_id=%q resume=%d", neu.GetRequestId(), neu.GetResumeFromSeq())
	}
}

// 新服务端发出的带 event_seq 的事件，完整往返后字段不丢。
func TestNewEventBytesRoundTrip(t *testing.T) {
	ev := &AgentEvent{
		SessionId:   "s1",
		Type:        AgentEvent_TOKEN,
		Data:        `{"content":"x"}`,
		TimestampMs: 1,
		EventSeq:    7,
		RunId:       "run-1",
		RunStatus:   RunStatus_RUNNING,
	}
	b, err := proto.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	var again AgentEvent
	if err := proto.Unmarshal(b, &again); err != nil {
		t.Fatal(err)
	}
	if again.GetEventSeq() != 7 || again.GetRunId() != "run-1" {
		t.Fatalf("new fields lost: %+v", &again)
	}
	if again.GetData() != `{"content":"x"}` {
		t.Fatalf("data lost: %q", again.GetData())
	}
}
