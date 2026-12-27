package main

import (
	"fmt"
	"os"

	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentkey/internal/attention"
)

func TestCodexReview(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	const auto = `approvals_reviewer = "auto_review"`
	for _, tc := range []struct {
		name, config, mode, tool, override string
		want                               attention.State
	}{
		{"auto", auto, "default", "Bash", "", attention.Working},
		{"never", `approval_policy = "never"`, "default", "Bash", "", attention.Working},
		{"question", auto, "dontAsk", "request_user_input", "", attention.Waiting},
		{"manual", auto, "default", "Bash", "user", attention.Waiting},
		{"profile", auto + "\nprofile='work'\n[profiles.work]\napprovals_reviewer='user'", "default", "Bash", "", attention.Waiting},
		{"unrelated", "[profiles.other]\n" + auto, "default", "Bash", "", attention.Waiting},
		{"broken", "[", "default", "Bash", "", attention.Waiting},
		{"no prompts", "", "dontAsk", "Bash", "", attention.Working},
		{"bypass", "", "bypassPermissions", "Bash", "", attention.Working},
		{"explicit", "", "default", "Bash", "auto_review", attention.Working},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("AGENT_KEY_CODEX_REVIEWER", tc.override)
			if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(tc.config), 0600); err != nil {
				t.Fatal(err)
			}
			payload := fmt.Sprintf(`{"hook_event_name":"PermissionRequest","session_id":"s","turn_id":"t","permission_mode":%q,"tool_name":%q}`, tc.mode, tc.tool)
			now := time.Now()
			e, err := attention.Decode("codex", "Linux", strings.NewReader(payload), now)
			if err != nil {
				t.Fatal(err)
			}
			classifyCodexReview(&e)
			var q attention.Queue
			q.Apply(e, now)
			if state, _ := q.Dashboard(); state != tc.want || (q.Pending() > 0) != (tc.want == attention.Waiting) {
				t.Fatalf("got %s, pending %d", state, q.Pending())
			}
		})
	}
}
