package attention

import (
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
		var previous [3]string
		for _, expected := range ids {
			picked, ok := NextSession(state, rows, previous)
			if !ok || picked.Session != expected {
				t.Fatalf("picked %q, want %q", picked.Session, expected)
			}
			previous = picked.Key()
		}
	}
	check(Disconnected)
	event("opencode", "a", `"kind":"connect","title":"Review the release"`)
	event("forge", "b", `"kind":"connect"`)
	check(Idle, "b", "a", "b")
	event("opencode", "a", `"kind":"resume"`)
	check(Working, "b", "a")
	event("forge", "b", `"kind":"resume"`)
	event("forge", "b", `"kind":"finish"`)
	check(Finished, "b", "b")
	event("opencode", "a", `"kind":"ask","request_id":"permission"`)
	event("opencode", "a", `"kind":"resume"`)
	event("opencode", "a", `"kind":"ask","request_id":"question","tool":"Question"`)
	check(Waiting, "a", "a")
	event("opencode", "a", `"kind":"reply","request_id":"permission"`)
	check(Waiting, "a")
	event("opencode", "a", `"kind":"reply","request_id":"question"`)
	check(Finished, "b")
	_, rows := q.Dashboard()
	if rows[1].Name() != "Review the release" {
		t.Fatalf("lost session title: %+v", rows[1])
	}
	event("forge", "b", `"kind":"disconnect"`)
	check(Working, "a")
	event("opencode", "a", `"kind":"disconnect"`)
	check(Disconnected)
	if _, ok := NextSession(Disconnected, nil, [3]string{}); ok {
		t.Fatal("selected an absent session")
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
