package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agentkey/internal/attention"
	"agentkey/internal/lights"
)

func TestLinuxCyclesConnectedSessionsWhileIdleOrWorking(t *testing.T) {
	s := &linuxService{
		lights: lightPreferences{config: lights.Defaults()},
		last:   make(map[string][3]string),
	}
	now := time.Now()
	first := attention.Event{Agent: "claude", Env: "Linux", Session: "first", Kind: "connect", At: now}
	second := attention.Event{Agent: "codex", Env: "Linux", Session: "second", Kind: "connect", At: now}
	s.queue.Apply(first, now)
	s.queue.Apply(second, now)
	for _, wantState := range []attention.State{attention.Idle, attention.Working} {
		state, rows := s.queue.Dashboard()
		if state != wantState {
			t.Fatalf("got %s, want %s", state, wantState)
		}
		clear(s.last)
		for _, wantID := range []string{"first", "second", "first"} {
			row, action, ok := s.next(state, rows)
			if !ok || row.Session != wantID {
				t.Fatalf("%s selected %q, want %q", state, row.Session, wantID)
			}
			s.last[action] = row.Key()
		}
		first.Kind = "resume"
		s.queue.Apply(first, now)
	}
}

func TestLinuxLoadsUpdatedPressDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "agent-key", "lights.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	config := lights.Defaults()
	idle := config.States[attention.Idle]
	idle.Press, idle.RGB = "priority", "#123456"
	config.States[attention.Idle] = idle
	working := config.States[attention.Working]
	working.Press = "dashboard"
	config.States[attention.Working] = working

	for _, tc := range []struct {
		name string
		data any
		idle string
	}{
		{"old config", config, "all"},
		{"new config with explicit priority", savedLights{Config: config, PressDefaultsVersion: 1}, "priority"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.data)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			prefs, err := loadLightPreferences()
			if err != nil {
				t.Fatal(err)
			}
			wantIdle := idle
			wantIdle.Press = tc.idle
			if prefs.config.States[attention.Idle] != wantIdle || prefs.config.States[attention.Working] != working {
				t.Fatalf("unexpected press settings: %+v", prefs.config.States)
			}
		})
	}
}

func TestLinuxDemoInputsReachTheHelper(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	listener, cleanup, err := listenLinux()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()

	service := &linuxService{inputs: make(chan bool, 2)}
	go func() {
		for i := 0; i < 2; i++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			service.request(conn)
		}
	}()
	for _, tc := range []struct {
		command string
		press   bool
	}{{"press", true}, {"touch", false}} {
		if err := runLinux([]string{"demo", tc.command}); err != nil {
			t.Fatal(err)
		}
		select {
		case press := <-service.inputs:
			if press != tc.press {
				t.Fatalf("%s delivered press=%v", tc.command, press)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s did not deliver an input", tc.command)
		}
	}
}

func TestLinuxDashboardRequiresLocalAccessToken(t *testing.T) {
	service := &linuxService{ctx: context.Background(), board: "Waiting for NeoKey"}
	now := time.Now()
	service.queue.Apply(attention.Event{Agent: "codex", Env: "Linux", Session: "test", Kind: "ask", Request: "demo", At: now}, now)
	for _, tc := range []struct {
		address, token string
		status         int
	}{
		{"example.com", "correct", http.StatusForbidden},
		{"127.0.0.1:4040", "", http.StatusForbidden},
		{"127.0.0.1:4040", "correct", http.StatusOK},
	} {
		req := httptest.NewRequest("GET", "http://"+tc.address+"/api/status", nil)
		req.Header.Set("X-Agent-Key", tc.token)
		res := httptest.NewRecorder()
		dashboardHandler(service, "127.0.0.1:4040", "correct").ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Fatalf("got HTTP %d, want %d", res.Code, tc.status)
		}
	}
}

func TestLinuxWindowClosureKeepsSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	wmctrl := filepath.Join(dir, "wmctrl")
	setWindows := func(body string) {
		t.Helper()
		if err := os.WriteFile(wmctrl, []byte("#!/bin/sh\n"+body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	session := attention.Event{Agent: "codex", Env: "Linux", Session: "id", Kind: "connect", At: now}
	key := [3]string{session.Agent, session.Env, session.Session}
	service := &linuxService{
		ctx: context.Background(), desktop: x11,
		links:         map[[3]string]linuxWindow{key: {ID: "0x012", Title: "Terminal", PID: 0}},
		closedWindows: make(map[[3]string]string),
	}
	service.queue.Apply(session, now)
	setWindows("exit 1\n")
	service.refreshDesktop()
	if service.links[key].Title != "Terminal" {
		t.Fatal("backend failure cleared a binding")
	}
	setWindows("exit 0\n")
	service.refreshDesktop()
	state, rows := service.queue.Dashboard()
	if state != attention.Idle || len(rows) != 1 || service.links[key].ID != "" || service.closedWindows[key] != "Terminal" {
		t.Fatalf("window closure should preserve the session and mark the link closed, got %v %v", state, rows)
	}
}

func TestNewQuestionBeforePreviouslyCycledReadySession(t *testing.T) {
	s := linuxService{lights: lightPreferences{config: lights.Defaults()}, last: make(map[string][3]string)}
	now := time.Now()
	send := func(session, kind string) {
		now = now.Add(time.Millisecond)
		s.queue.Apply(attention.Event{Agent: "codex", Env: "Linux", Session: session, Kind: kind, Tool: "request_user_input_async", Request: "q", At: now}, now)
	}
	send("done", "resume")
	send("done", "finish")
	send("question", "resume")
	send("question", "finish")
	s.last["priority"] = [3]string{"codex", "Linux", "question"}
	send("question", "resume")
	send("question", "ask")
	next, _, ok := s.next(s.queue.Dashboard())
	if !ok || next.Session != "question" {
		t.Fatalf("new question skipped for %q", next.Session)
	}
	s.lastPress = now
	next, _, ok = s.next(s.queue.Dashboard())
	if !ok || next.Session != "done" {
		t.Fatal("repeated presses should still cycle")
	}
}

func TestNestedQuestionUsesAncestorWindow(t *testing.T) {
	s := linuxService{links: map[[3]string]linuxWindow{{"codex", "Linux", "root"}: {ID: "root-window"}}}
	now := time.Now()
	for _, pair := range [][2]string{{"root", ""}, {"child", "root"}, {"leaf", "child"}} {
		s.queue.Apply(attention.Event{Agent: "codex", Env: "Linux", Session: pair[0], Parent: pair[1], Kind: "resume", At: now}, now)
	}
	row := attention.Session{Event: attention.Event{Agent: "codex", Env: "Linux", Session: "leaf", Parent: "child"}}
	if w, ok := s.sessionWindow(row); !ok || w.ID != "root-window" {
		t.Fatal("missing ancestor link")
	}
	s.links[row.ParentKey()] = linuxWindow{ID: "child-window"}
	if w, ok := s.sessionWindow(row); !ok || w.ID != "child-window" {
		t.Fatal("nearest link should win")
	}
}

func TestPressBeforeWindowScan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	marker := filepath.Join(dir, "focused")
	script := `#!/bin/sh
case "$1" in
-j) echo '[{"address":"0x123","pid":` + fmt.Sprint(os.Getpid()) + `,"mapped":true,"class":"ghostty","title":"Build | robot"}]' ;;
dispatch) echo "$3" > "$FOCUS_TEST"; echo ok ;;
esac
`
	t.Setenv("FOCUS_TEST", marker)
	if err := os.WriteFile(filepath.Join(dir, "hyprctl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	s := linuxService{ctx: context.Background(), desktop: hyprland, links: make(map[[3]string]linuxWindow), last: make(map[string][3]string), lights: lightPreferences{config: lights.Defaults()}}
	now := time.Now()
	s.queue.Apply(attention.Event{Agent: "codex", Session: "a", Env: "Linux", Kind: "ask", Request: "q", Tool: "request_user_input_async", At: now, Title: "Build", Cwd: "/src/robot"}, now)
	s.handleInput(true)
	if data, err := os.ReadFile(marker); err != nil || string(data) != "address:0x123\n" {
		t.Fatalf("first press did not focus window: %q %v", data, err)
	}
}
