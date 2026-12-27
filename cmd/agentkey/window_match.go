package main

import (
	"strings"
	"unicode"

	"agentkey/internal/attention"
)

// Use whole words so similarly named projects do not claim each other's windows.
func windowMatch(row attention.Session, title, application string) int {
	words := func(value string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(value), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}), " ") + " "
	}
	window := words(title)
	name := words(row.Title)
	// Codex terminals use "thread | project", often prefixed by a spinner.
	// A browser tab or shell path can otherwise win on the project alone.
	if row.Agent == "codex" && terminalApp(application) {
		thread, project, ok := strings.Cut(title, " | ")
		expected := words(row.Name())
		if ok && expected != "  " && words(thread) == expected {
			if row.Project() != "" && words(project) == words(row.Project()) {
				return 5
			}
			// A hook may run in a subdirectory or omit the project.
			if name == expected && words(project) == name {
				return 4
			}
		}
	}
	if name != "  " && name == window {
		return 3
	}
	if len(strings.TrimSpace(name)) >= 4 && strings.Contains(window, name) {
		return 2
	}
	project := words(row.Project())
	if len(strings.TrimSpace(project)) < 3 || !strings.Contains(window, project) {
		return 0
	}
	// A project name alone is insufficient evidence for a browser or unrelated app.
	if terminalApp(application) || strings.Contains(window, words(row.AgentName())) {
		return 1
	}
	return 0
}

func terminalApp(application string) bool {
	app := strings.ToLower(application)
	for _, candidate := range []string{"terminal", "cascadia", "konsole", "kitty", "alacritty", "foot", "wezterm", "xterm", "code", "cursor", "ghostty", "warp", "conhost"} {
		if strings.Contains(app, candidate) {
			return true
		}
	}
	return false
}

func uniqueWindow[T any](row attention.Session, windows []T, describe func(T) (string, string)) (T, bool) {
	var selected T
	best, tied := 0, false
	for _, candidate := range windows {
		title, app := describe(candidate)
		score := windowMatch(row, title, app)
		if score > best {
			selected, best, tied = candidate, score, false
		} else if score == best && score > 0 {
			tied = true
		}
	}
	return selected, best > 0 && !tied
}
