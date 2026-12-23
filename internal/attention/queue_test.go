package attention

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCapturedClaudeTurns(t *testing.T) {
	f, err := os.Open("testdata/claude-2.1.238.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var q Queue
	now := time.Unix(99999, 0)
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		now = now.Add(time.Second)
		e, err := Decode("claude", "Windows", bytes.NewReader(scan.Bytes()), now)
		if err != nil {
			t.Fatal(err)
		}
		q.Apply(e, now)
		want := 0
		if e.Kind == "ask" || e.Kind == "fallback" {
			want = 1
		}
		if q.Pending() != want {
			t.Fatalf("%s: pending %d, want %d", e.Kind, q.Pending(), want)
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestSelectionAndResolutionAcrossEnvironments(t *testing.T) {
	var q Queue
	now := time.Now()
	a := Event{Agent: "opencode", Env: "Windows", Session: "same", Request: "r", Cwd: `C:\work\robot`, Kind: "ask", At: now}
	b := a
	b.Env = "WSL/Ubuntu"
	b.Cwd = "/src/robot"
	c := b
	c.Request = "r2"
	q.Apply(a, now)
	q.Apply(b, now)
	state, rows := q.Dashboard()
	first, ok := NextSession(rows, "priority", [3]string{})
	if !ok || first.Env != "WSL/Ubuntu" || first.Project() != "robot" {
		t.Fatal(first)
	}
	next, _ := NextSession(rows, "priority", first.Key())
	if next.Env != a.Env || next.Project() != first.Project() {
		t.Fatal(next)
	}
	q.Apply(c, now)
	q.Apply(b, now)
	if q.Pending() != 3 {
		t.Fatal("duplicate or cycling changed request count", q.Pending())
	}
	b.Kind = "reply"
	q.Apply(b, now)
	b.Kind = "ask"
	q.Apply(b, now)
	if q.Pending() != 2 {
		t.Fatal("reopened replied request")
	}
	c.Kind = "finish"
	q.Apply(c, now)
	state, rows = q.Dashboard()
	last, _ := NextSession(rows, "priority", [3]string{})
	if q.Pending() != 1 || state != Waiting || last.Env != a.Env {
		t.Fatal("cleared the other environment", last)
	}
	a.Kind = "finish"
	q.Apply(a, now)
	state, _ = q.Dashboard()
	if q.Pending() != 0 || state != Finished {
		t.Fatal("completion was not represented in the dashboard")
	}
}

func TestFallbackAndExpiry(t *testing.T) {
	var q Queue
	now := time.Now()
	e := Event{Agent: "claude", Env: "Windows", Session: "s", Kind: "ask", Tool: "Bash", At: now}
	q.Apply(e, now)
	reply := e
	reply.Kind = "reply"
	reply.Request = "tool-1"
	reply.Tool = "Read"
	q.Apply(reply, now)
	if q.Pending() != 1 {
		t.Fatal("unrelated tool cleared permission")
	}
	reply.Tool = "Bash"
	q.Apply(reply, now)
	e.Kind = "fallback"
	e.At = now.Add(time.Second)
	q.Apply(e, e.At)
	if q.Pending() != 0 {
		t.Fatal("late notification reopened request")
	}
	e.Kind = "ask"
	q.Apply(e, e.At)
	if q.Pending() != 1 {
		t.Fatal("new immediate permission was suppressed")
	}
	q.Expire(e.At.Add(lifetime + time.Second))
	if q.Pending() != 0 {
		t.Fatal("stale request")
	}
}

func TestDecodeRedactsAndIgnoresIdle(t *testing.T) {
	raw := `{"hook_event_name":"PermissionRequest","cwd":"C:/test","session_id":"s","tool_input":{"command":"SECRET"},"transcript_path":"SECRET"}`
	e, err := Decode("claude", "Windows", strings.NewReader(raw), time.Now())
	data, _ := json.Marshal(e)
	if err != nil || bytes.Contains(data, []byte("SECRET")) {
		t.Fatal(err, string(data))
	}
	_, err = Decode("claude", "Windows", strings.NewReader(`{"session_id":"s","hook_event_name":"Notification","notification_type":"idle_prompt"}`), time.Now())
	if err == nil {
		t.Fatal("idle notification became an alert")
	}
}

func TestFallbackFollowsToolLifecycle(t *testing.T) {
	now := time.Now()
	var q Queue
	e := Event{Agent: "claude", Env: "WSL/Ubuntu", Session: "s", Tool: "Bash", Request: "id-1"}
	send := func(kind string, delay time.Duration) {
		now = now.Add(delay)
		event := e
		event.Kind = kind
		event.At = now
		if kind == "fallback" {
			event.Request = ""
			event.Tool = ""
		}
		q.Apply(event, now)
	}
	send("prepare", time.Second)
	send("fallback", time.Second)
	if q.Pending() != 1 {
		t.Fatal("missing fallback")
	}
	send("reply", time.Second)
	send("fallback", time.Minute)
	if q.Pending() != 0 {
		t.Fatal("late fallback reopened resolved alert")
	}
	e.Request = "id-2"
	send("prepare", time.Second)
	send("fallback", time.Second)
	if q.Pending() != 1 {
		t.Fatal("missing next prompt")
	}
}

func TestCapturedOpenCodeEvents(t *testing.T) {
	f, err := os.Open("testdata/opencode-1.18.21.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var q Queue
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		now := time.Now()
		e, err := Decode("opencode", "WSL/Ubuntu", bytes.NewReader(scan.Bytes()), now)
		if err != nil {
			t.Fatal(err)
		}
		q.Apply(e, now)
		want := 0
		if e.Kind == "ask" {
			want = 1
		}
		if q.Pending() != want {
			t.Fatal(e, q.Pending())
		}
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestConsoleFollowsSelectedSession(t *testing.T) {
	var q Queue
	now := time.Now()
	console := &WindowRef{Handle: 17, PID: 42, Created: 100}
	e := Event{Agent: "claude", Env: "Windows", Session: "s", Cwd: "/same", Kind: "fallback", At: now, Console: console}
	q.Apply(e, now)
	// Upgrade an ID-less fallback even if this forwarder couldn't see the console.
	e.Kind, e.Request, e.Console = "ask", "r", nil
	q.Apply(e, now)
	other := e
	other.Env = "WSL/Ubuntu"
	q.Apply(other, now)
	_, rows := q.Dashboard()
	b, _ := NextSession(rows, "priority", [3]string{})
	a, _ := NextSession(rows, "priority", b.Key())
	if a.Kind != "ask" || a.Console != console {
		t.Fatalf("lost upgraded alert's console: %+v", a)
	}
	if b.Env != other.Env || b.Console != nil {
		t.Fatalf("console crossed environments: %+v", b)
	}
}

func TestDismissSessionUntilDisconnect(t *testing.T) {
	now := time.Now()
	event := Event{Agent: "opencode", Env: "Linux", Session: "child", Parent: "parent", Kind: "ask", Request: "request", At: now}
	var q Queue
	q.Apply(event, now)
	if !q.Dismiss([3]string{"opencode", "Linux", "child"}, now) || q.Pending() != 0 {
		t.Fatal("dismiss did not remove the pending request")
	}
	event.At = now.Add(time.Second)
	q.Apply(event, event.At)
	if state, rows := q.Dashboard(); state != Disconnected || len(rows) != 0 {
		t.Fatal("dismissed session returned before disconnect")
	}
	event.Kind, event.At = "disconnect", now.Add(2*time.Second)
	q.Apply(event, event.At)
	event.Kind, event.At = "connect", now.Add(3*time.Second)
	q.Apply(event, event.At)
	if _, rows := q.Dashboard(); len(rows) != 1 || rows[0].Parent != "parent" {
		t.Fatalf("reconnected session or parent link missing: %+v", rows)
	}
}
