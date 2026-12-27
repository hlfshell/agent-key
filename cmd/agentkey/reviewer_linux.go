package main

import (
	"os"
	"path/filepath"

	"agentkey/internal/attention"
	"github.com/pelletier/go-toml/v2"
)

// PermissionRequest precedes the reviewer decision. An automatic review is
// work in progress, not evidence of an interactive prompt. Never answer a hook.
func classifyCodexReview(e *attention.Event) {
	if e.Agent != "codex" || e.Kind != "ask" || e.IsQuestion() {
		return
	}
	switch os.Getenv("AGENT_KEY_CODEX_REVIEWER") {
	case "user":
		return
	case "auto_review":
		e.Kind = "update"
		return
	}
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return
		}
		home = filepath.Join(dir, ".codex")
	}
	// Parse only reviewer settings and discard the rest. If configuration
	// is missing or invalid, keep the alert.
	data, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil {
		return
	}
	type Policy struct {
		Reviewer string `toml:"approvals_reviewer"`
		Approval string `toml:"approval_policy"`
	}
	var config struct {
		Policy
		Profile  string            `toml:"profile"`
		Profiles map[string]Policy `toml:"profiles"`
	}
	if toml.Unmarshal(data, &config) != nil {
		return
	}
	if config.Profile != "" {
		override, ok := config.Profiles[config.Profile]
		if !ok {
			return
		}
		if override.Reviewer != "" {
			config.Reviewer = override.Reviewer
		}
		if override.Approval != "" {
			config.Approval = override.Approval
		}
	}
	if config.Reviewer == "auto_review" || config.Approval == "never" {
		e.Kind = "update"
	}
}
