// Package setup edits the selected agents' per-user files.
package setup

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"strings"
)

//go:embed opencode.js
var plugin string

//go:embed opencode_v1.js
var previousPlugin string

type Target struct{ Agent, Env, File, Executable string }

func Plugin(t Target) []byte {
	return renderPlugin(t, plugin)
}

func renderPlugin(t Target, source string) []byte {
	exe, _ := json.Marshal(t.Executable)
	env, _ := json.Marshal(t.Env)
	return []byte(strings.NewReplacer("__EXECUTABLE__", string(exe), "__ENVIRONMENT__", string(env)).Replace(source))
}

func AtomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".agentkey-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if info, err := os.Stat(path); err == nil {
		if err = f.Chmod(info.Mode().Perm()); err != nil {
			f.Close()
			return err
		}
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func group(t Target, event string) map[string]any {
	// Claude Code 2.1.139+ exec form preserves native and WSL paths verbatim.
	hook := map[string]any{"type": "command", "command": t.Executable, "args": []any{"event", "claude", t.Env}, "timeout": json.Number("3")}
	g := map[string]any{"hooks": []any{hook}}
	if event == "Notification" {
		g["matcher"] = "permission_prompt"
	}
	return g
}

func claudeSettings(t Target, data []byte, install bool) ([]byte, error) {
	root := map[string]any{}
	if len(data) > 0 {
		if !json.Valid(data) {
			return nil, errors.New("invalid settings JSON")
		}
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if err := d.Decode(&root); err != nil {
			return nil, err
		}
		if root == nil {
			return nil, errors.New("expected settings object")
		}
	}
	hooks, ok := root["hooks"].(map[string]any)
	if !ok {
		if _, exists := root["hooks"]; exists {
			return nil, errors.New("expected hooks object")
		}
		if !install {
			return data, nil
		}
		hooks = map[string]any{}
		root["hooks"] = hooks
	}
	changed := false
	for _, event := range []string{"SessionStart", "PreToolUse", "PermissionRequest", "Notification", "PostToolUse", "PostToolUseFailure", "UserPromptSubmit", "Stop", "SessionEnd"} {
		groups, ok := hooks[event].([]any)
		if _, exists := hooks[event]; exists && !ok {
			return nil, fmt.Errorf("%s hooks must be an array", event)
		}
		own := group(t, event)
		found := false
		cleaned := make([]any, 0, len(groups))
		for _, entry := range groups {
			g, ok := entry.(map[string]any)
			handlers, valid := g["hooks"].([]any)
			if !ok || !valid || !reflect.DeepEqual(g["matcher"], own["matcher"]) {
				cleaned = append(cleaned, entry)
				continue
			}
			wanted := own["hooks"].([]any)[0]
			kept := make([]any, 0, len(handlers))
			for _, h := range handlers {
				if reflect.DeepEqual(h, wanted) {
					found = true
					if !install {
						changed = true
						continue
					}
				}
				kept = append(kept, h)
			}
			if len(kept) == len(handlers) {
				cleaned = append(cleaned, g)
				continue
			}
			if len(kept) > 0 {
				g["hooks"] = kept
				cleaned = append(cleaned, g)
			}
		}
		if install && !found {
			cleaned = append(cleaned, own)
			changed = true
		}
		if len(cleaned) > 0 {
			hooks[event] = cleaned
		} else if found && !install {
			delete(hooks, event)
		}

	}
	if !changed {
		return data, nil
	}
	if len(hooks) == 0 {
		delete(root, "hooks")
	}
	out, err := json.MarshalIndent(root, "", "  ")
	return append(out, '\n'), err
}

// Apply only removes the exact generated plugin or matching Claude hook groups.
func Apply(t Target, install bool) error {
	old, err := os.ReadFile(t.File)
	missing := os.IsNotExist(err)
	if err != nil && !missing {
		return err
	}
	if missing && !install {
		return nil
	}
	switch t.Agent {
	case "opencode":
		data := Plugin(t)
		current := bytes.Equal(data, old)
		if !missing && !current && !bytes.Equal(renderPlugin(t, previousPlugin), old) {
			return fmt.Errorf("existing plugin differs, preserved %s", t.File)
		}
		if !install {
			return os.Remove(t.File)
		}
		if !current {
			return AtomicWrite(t.File, data)
		}
	case "claude":
		if !missing && len(old) == 0 {
			return errors.New("empty Claude settings file; preserved")
		}
		data, err := claudeSettings(t, old, install)
		if err != nil {
			return fmt.Errorf("%s: %w", t.File, err)
		}
		if !bytes.Equal(data, old) {
			return AtomicWrite(t.File, data)
		}
	default:
		return errors.New("unknown agent")
	}
	return nil
}
