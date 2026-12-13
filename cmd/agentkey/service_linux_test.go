package main

import (
	"context"
	"encoding/json"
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
