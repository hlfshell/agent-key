package main

import (
	"testing"

	"agentkey/internal/attention"
)

func TestUniqueWindowUsesTitleAndRejectsTies(t *testing.T) {
	s := attention.Session{Event: attention.Event{Agent: "claude", Cwd: "/src/agent-key", Title: "Review changes"}}
	type window struct{ title, app string }
	windows := []window{{"agent-key", "Firefox"}, {"agent-key", "WindowsTerminal"}, {"Review changes — agent-key", "VS Code"}}
	describe := func(w window) (string, string) { return w.title, w.app }
	if w, ok := uniqueWindow(s, windows, describe); !ok || w != windows[2] {
		t.Fatalf("got %+v, want title match", w)
	}
	windows = append(windows, windows[2])
	if _, ok := uniqueWindow(s, windows, describe); ok {
		t.Fatal("tied windows should be left for manual selection")
	}
}

func TestSessionGroupsCollapseAndScopeChildren(t *testing.T) {
	parent := attention.Session{Event: attention.Event{Agent: "claude", Env: "Linux", Session: "parent"}}
	child := attention.Session{Event: attention.Event{Agent: "claude", Env: "Linux", Session: "child", Parent: "parent"}}
	other := attention.Session{Event: attention.Event{Agent: "claude", Env: "Windows", Session: "child", Parent: "parent"}}
	rows := []attention.Session{child, parent, other}
	if got := visibleSessionRows(rows, nil); len(got) != 2 || got[0].children != 1 || got[1].Key() != other.Key() {
		t.Fatalf("unexpected collapsed groups: %+v", got)
	}
	if got := visibleSessionRows(rows, map[[3]string]bool{parent.Key(): true}); len(got) != 3 || got[1].depth != 1 || got[1].Key() != child.Key() {
		t.Fatalf("unexpected expanded groups: %+v", got)
	}
}
