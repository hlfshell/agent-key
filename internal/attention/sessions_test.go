package attention

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDashboardLifecycleAndCycling(t *testing.T) {
	var q Queue
	now := time.Now()
	event := func(agent, sessionID, body string) {
		t.Helper()
		now = now.Add(time.Second)
		e, err := Decode(agent, "WSL/Ubuntu", strings.NewReader(`{"session_id":"`+sessionID+`",`+body+`}`), now)
		if err != nil {
			t.Fatal(err)
		}
		q.Apply(e, now)
	}
	check := func(want State, ids ...string) {
		t.Helper()
		state, rows := q.Dashboard()
		if state != want {
			t.Fatalf("got %s with %+v, want %s", state, rows, want)
		}
		if len(ids) == 0 {
			if row, ok := NextSession(rows, "priority", [3]string{}); ok {
				t.Fatalf("expected dashboard, selected %v", row)
			}
		}
		var previous [3]string
		for _, expected := range ids {
			picked, ok := NextSession(rows, "priority", previous)
			if !ok || picked.Session != expected {
				t.Fatalf("picked %q, want %q", picked.Session, expected)
			}
			previous = picked.Key()
		}
	}
	check(Disconnected)
	event("opencode", "a", `"kind":"connect","title":"Review the release"`)
	event("forge", "b", `"kind":"connect"`)
	check(Idle)
	event("opencode", "a", `"kind":"resume"`)
	check(Working)
	event("forge", "b", `"kind":"resume"`)
	event("forge", "b", `"kind":"finish"`)
	check(Finished, "b", "b")
	event("opencode", "a", `"kind":"ask","request_id":"permission"`)
	event("opencode", "a", `"kind":"resume"`)
	event("opencode", "a", `"kind":"ask","request_id":"question","tool":"Question"`)
	check(Waiting, "a", "b", "a")
	event("opencode", "a", `"kind":"reply","request_id":"permission"`)
	check(Waiting, "a", "b")
	event("opencode", "a", `"kind":"reply","request_id":"question"`)
	check(Finished, "b")
	_, rows := q.Dashboard()
	if rows[1].Name() != "Review the release" {
		t.Fatalf("lost session title: %+v", rows[1])
	}
	event("forge", "b", `"kind":"disconnect"`)
	check(Working)
	event("opencode", "a", `"kind":"disconnect"`)
	check(Disconnected)
}

func TestPressModes(t *testing.T) {
	rows := []Session{
		{Event: Event{Session: "idle"}, State: Idle},
		{Event: Event{Session: "working"}, State: Working},
		{Event: Event{Session: "ready"}, State: Finished},
		{Event: Event{Session: "question", Tool: "Question"}, State: Waiting},
		{Event: Event{Session: "permission"}, State: Waiting},
	}
	for _, tc := range []struct{ mode, previous, want string }{
		{"all", "idle", "working"},
		{"all", "permission", "idle"},
		{"waiting", "permission", "question"},
		{"waiting", "question", "permission"},
		{"finished", "permission", "ready"},
		{"priority", "missing", "permission"},
		{"priority", "question", "ready"},
		{"dashboard", "", ""},
		{"none", "", ""},
	} {
		got, ok := NextSession(rows, tc.mode, [3]string{"", "", tc.previous})
		if ok != (tc.want != "") || got.Session != tc.want {
			t.Errorf("%s after %q selected %q, want %q", tc.mode, tc.previous, got.Session, tc.want)
		}
	}
}

func TestClaudeQuestionBecomesAlert(t *testing.T) {
	now := time.Now()
	e, err := Decode("claude", "Windows", strings.NewReader(
		`{"session_id":"s","hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_use_id":"q"}`), now)
	if err != nil {
		t.Fatal(err)
	}
	var q Queue
	q.Apply(e, now)
	state, _ := q.Dashboard()
	if state != Waiting {
		t.Fatal(state)
	}
}

func TestCodexPermissionLifecycle(t *testing.T) {
	var q Queue
	now := time.Now()
	apply := func(hook string, fields string, want State) {
		t.Helper()
		now = now.Add(time.Second)
		payload := `{"session_id":"codex-test","hook_event_name":"` + hook + `"` + fields + `}`
		event, err := Decode("codex", "Linux", strings.NewReader(payload), now)
		if err != nil {
			t.Fatal(err)
		}
		q.Apply(event, now)
		state, _ := q.Dashboard()
		if state != want {
			t.Fatalf("%s: got %s, want %s", hook, state, want)
		}
	}
	apply("SessionStart", "", Idle)
	apply("UserPromptSubmit", `,"turn_id":"turn-1"`, Working)
	tool := `,"turn_id":"turn-1","tool_name":"Bash"`
	apply("PermissionRequest", tool, Waiting)
	apply("PermissionRequest", tool, Waiting)
	if q.Pending() != 1 {
		t.Fatal("duplicate hook reopened the request")
	}
	apply("PostToolUse", tool+`,"tool_use_id":"first-call"`, Working)
	apply("PermissionRequest", tool, Waiting)
	apply("Stop", `,"turn_id":"turn-1"`, Finished)
	apply("SessionEnd", "", Disconnected)
}

func TestPressPriorityAndMultipleRequestsInOneSession(t *testing.T) {
	var q Queue
	now := time.Now()
	apply := func(id, kind, request, tool string) {
		q.Apply(Event{Agent: "test", Env: "Linux", Session: id, Kind: kind, Request: request, Tool: tool, At: now}, now)
		now = now.Add(time.Millisecond)
	}
	apply("a-question", "ask", "question", "Question")
	apply("b-both", "ask", "question", "Question")
	apply("b-both", "ask", "approval", "Bash")
	apply("c-ready", "resume", "", "")
	apply("c-ready", "finish", "", "")
	apply("d-idle", "connect", "", "")

	check := func(want ...string) {
		t.Helper()
		_, rows := q.Dashboard()
		order := pressOrder(rows, "priority")
		if len(order) != len(want) {
			t.Fatalf("got order %v, want %v", order, want)
		}
		for i, id := range want {
			if order[i].Session != id {
				t.Fatalf("got order %v, want %v", order, want)
			}
		}
	}
	check("b-both", "a-question", "c-ready")
	apply("b-both", "reply", "approval", "Bash")
	check("a-question", "b-both", "c-ready")
}

func TestCodexQuestionHookLifecycle(t *testing.T) {
	var q Queue
	now := time.Now()
	for _, hook := range []string{"PreToolUse", "PostToolUse"} {
		payload := fmt.Sprintf(`{"session_id":"s","hook_event_name":%q,"tool_name":"request_user_input","turn_id":"turn","tool_use_id":"call"}`, hook)
		event, err := Decode("codex", "Linux", strings.NewReader(payload), now)
		if err != nil {
			t.Fatal(err)
		}
		q.Apply(event, now)
		_, rows := q.Dashboard()
		waiting := hook == "PreToolUse"
		if (q.Pending() > 0) != waiting || (rows[0].AlertLabel() == "Question waiting") != waiting {
			t.Fatalf("unexpected session state after %s: %v", hook, rows)
		}
		now = now.Add(time.Second)
	}
}

func TestOpenCodeQuestionLabel(t *testing.T) {
	now := time.Now()
	payload := `{"session_id":"s","kind":"ask","request_id":"q","tool":"Question"}`
	event, err := Decode("opencode", "Linux", strings.NewReader(payload), now)
	if err != nil {
		t.Fatal(err)
	}
	var q Queue
	q.Apply(event, now)
	_, rows := q.Dashboard()
	if len(rows) != 1 || rows[0].AlertLabel() != "Question waiting" {
		t.Fatal(rows)
	}
}

func TestCodexAsyncQuestionWhileWorking(t *testing.T) {
	for _, end := range []string{"UserPromptSubmit", "Stop", "Interrupt", "SessionEnd"} {
		t.Run(end, func(t *testing.T) {
			var q Queue
			now := time.Now()
			apply := func(hook, tool, response string) {
				t.Helper()
				now = now.Add(time.Millisecond)
				raw := fmt.Sprintf(`{"hook_event_name":%q,"session_id":"s","turn_id":"t","tool_name":%q,"tool_use_id":"id","tool_response":%s}`, hook, tool, response)
				e, err := Decode("codex", "Linux", strings.NewReader(raw), now)
				if err != nil {
					t.Fatal(err)
				}
				q.Apply(e, now)
			}
			apply("UserPromptSubmit", "", "null")
			apply("PostToolUse", "request_user_input_async", `{"accepted":true}`)
			apply("PostToolUse", "request_user_input_async", `"{\"accepted\":true}"`)
			apply("PostToolUse", "Bash", "null")
			state, rows := q.Dashboard()
			next, ok := NextSession(rows, "priority", [3]string{})
			if state != Waiting || !ok || next.AlertLabel() != "Question waiting" || q.Pending() != 1 {
				t.Fatal(state, rows)
			}
			apply(end, "", "null")
			if q.Pending() != 0 {
				t.Fatal("stale async question")
			}
		})
	}
	for _, raw := range []string{`{"accepted":false}`, `"invalid arguments"`, `null`} {
		if acceptedQuestion([]byte(raw)) {
			t.Fatal(raw)
		}
	}
}

func TestCodexHelperStartsMidTurn(t *testing.T) {
	var q Queue
	now := time.Now()
	event := Event{Agent: "codex", Env: "Linux", Session: "s", Kind: "reply", Request: "turn/Bash", At: now}
	q.Apply(event, now)
	if state, _ := q.Dashboard(); state != Working {
		t.Fatal(state)
	}
	event.Kind = "finish"
	event.At = now.Add(time.Second)
	q.Apply(event, event.At)
	event.Kind = "reply"
	event.At = now.Add(2 * time.Second)
	q.Apply(event, event.At)
	if state, _ := q.Dashboard(); state != Finished {
		t.Fatal("late reply reopened a finished session")
	}
}
