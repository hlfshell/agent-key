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
	app := strings.ToLower(application)
	for _, candidate := range []string{"terminal", "cascadia", "konsole", "kitty", "alacritty", "foot", "wezterm", "xterm", "code", "cursor", "ghostty", "warp", "conhost"} {
		if strings.Contains(app, candidate) {
			return 1
		}
	}
	if strings.Contains(window, words(row.AgentName())) {
		return 1
	}
	return 0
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
