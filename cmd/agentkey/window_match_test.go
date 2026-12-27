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

func TestCodexWindowDisambiguation(t *testing.T) {
	describe := func(w [2]string) (string, string) { return w[0], w[1] }
	row := attention.Session{Event: attention.Event{Agent: "codex", Cwd: "/projects/assembled", Title: "assembled"}}
	terminal := [2]string{"⠧ assembled | assembled", "com.mitchellh.ghostty"}
	candidates := [][2]string{{"~/projects/assembled", "com.mitchellh.ghostty"}, {"assembled", "Firefox"}, terminal}
	for _, tc := range [][2]string{{"assembled", "/projects/assembled"}, {"", "/projects/assembled"}, {"assembled", ""}, {"assembled", "/projects/assembled/subdir"}} {
		row.Title, row.Cwd = tc[0], tc[1]
		if got, ok := uniqueWindow(row, candidates, describe); !ok || got != terminal {
			t.Fatalf("title and cwd %q: got %v, %v", tc, got, ok)
		}
		if _, ok := uniqueWindow(row, append(candidates, terminal), describe); ok {
			t.Fatal("identical terminals must stay ambiguous")
		}
	}
}
