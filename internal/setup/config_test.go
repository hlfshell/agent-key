package setup

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInstallReinstallUninstall(t *testing.T) {
	target := Target{"claude", "WSL/Dev Work", filepath.Join(t.TempDir(), "settings.json"), "/mnt/c/Users/A B/O'Brien/agentkey.exe"}
	original := []byte(`{"setting":123456789012345678,"hooks":{"Stop":[{"hooks":[{"type":"command","command":"unrelated"}]}]}}`)
	if err := os.WriteFile(target.File, original, 0600); err != nil {
		t.Fatal(err)
	}
	apply := func(on bool) []byte {
		t.Helper()
		if err := Apply(target, on); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(target.File)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := apply(true)
	if !bytes.Equal(first, apply(true)) {
		t.Fatal("reinstall changed settings")
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(first, &root); err != nil {
		t.Fatal(err)
	}
	var hooks map[string][]struct {
		Hooks []struct {
			Command string
			Args    []string
		}
	}
	if err := json.Unmarshal(root["hooks"], &hooks); err != nil {
		t.Fatal(err)
	}
	command := hooks["PermissionRequest"][0].Hooks[0]
	if command.Command != target.Executable || strings.Join(command.Args, "|") != "event|claude|WSL/Dev Work" {
		t.Fatal(command)
	}
	removed := apply(false)
	var compact bytes.Buffer
	json.Compact(&compact, removed)
	if !strings.Contains(compact.String(), "123456789012345678") || !strings.Contains(compact.String(), "unrelated") || strings.Contains(compact.String(), "agentkey") {
		t.Fatal(string(removed))
	}
}

func TestPreserveForeignFiles(t *testing.T) {
	for _, agent := range []string{"claude", "opencode"} {
		target := Target{agent, "Windows", filepath.Join(t.TempDir(), "config"), "C:/Key.exe"}
		foreign := []byte("existing user data")
		os.WriteFile(target.File, foreign, 0600)
		for _, install := range []bool{true, false} {
			if err := Apply(target, install); err == nil {
				t.Fatal("overwrote foreign config", agent)
			}
			got, _ := os.ReadFile(target.File)
			if !bytes.Equal(got, foreign) {
				t.Fatal(agent)
			}
		}
	}
}

func TestUpgradeGeneratedOpenCodePlugin(t *testing.T) {
	target := Target{"opencode", "WSL/Ubuntu", filepath.Join(t.TempDir(), "agent-key.js"), "/mnt/c/agent-key/agentkey.exe"}
	if err := os.WriteFile(target.File, renderPlugin(target, previousPlugin), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Apply(target, true); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target.File)
	if err != nil || !bytes.Equal(got, renderPlugin(target, plugin)) {
		t.Fatalf("did not upgrade generated plugin: %v", err)
	}
}

func TestCodexHooksPreserveExistingConfiguration(t *testing.T) {
	target := Target{"codex", "Linux", filepath.Join(t.TempDir(), "hooks.json"), "/home/user's dir/agentkey"}
	original := []byte(`{"description":"existing hooks","hooks":{"Stop":[{"matcher":"","hooks":[{"type":"command","command":"existing-command"}]}]}}`)
	if err := os.WriteFile(target.File, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Apply(target, true); err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(target.File)
	if err != nil {
		t.Fatal(err)
	}
	var root struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string
			}
		}
	}
	if err := json.Unmarshal(installed, &root); err != nil {
		t.Fatal(err)
	}
	command := root.Hooks["PermissionRequest"][0].Hooks[0].Command
	if command != `'/home/user'"'"'s dir/agentkey' event codex 'Linux'` {
		t.Fatal(command)
	}
	if err := Apply(target, false); err != nil {
		t.Fatal(err)
	}
	removed, err := os.ReadFile(target.File)
	if err != nil {
		t.Fatal(err)
	}
	var before, after any
	if err := json.Unmarshal(original, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(removed, &after); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("installation changed unrelated hooks: %s", removed)
	}
}
