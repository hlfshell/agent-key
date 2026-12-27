package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLinuxAutostartEntryOwnership(t *testing.T) {
	entry := autostartEntry(t.TempDir())
	if err := writeAutostartEntry(entry, "/opt/agent key%/agentkey", true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(entry)
	if err != nil || !strings.Contains(string(data), "Exec=env \"/opt/agent key%%/agentkey\" serve\n") {
		t.Fatalf("startup entry: %s, %v", data, err)
	}
	if err := writeAutostartEntry(entry, "", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(entry); !os.IsNotExist(err) {
		t.Fatalf("startup entry survived uninstall: %v", err)
	}
	foreign := []byte("[Desktop Entry]\nExec=/usr/bin/example\n")
	if err := os.WriteFile(entry, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	for _, enable := range []bool{true, false} {
		if err := writeAutostartEntry(entry, "/usr/bin/agentkey", enable); err == nil {
			t.Fatal("expected a conflict for an unrelated startup entry")
		}
		got, err := os.ReadFile(entry)
		if err != nil || string(got) != string(foreign) {
			t.Fatalf("unrelated startup entry changed: %q, %v", got, err)
		}
	}
}

func TestHyprlandAutostartPreservesConfig(t *testing.T) {
	for _, name := range []string{"hyprland.conf", "hyprland.lua"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			original := "# unrelated settings\n"
			if filepath.Ext(name) == ".lua" {
				original = "-- unrelated settings\n"
			}
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			for _, command := range []string{"'/opt/old/agentkey' serve", "'/opt/agent key/agentkey' serve"} {
				if err := updateHyprlandAutostart(path, command, true); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(path)
				if err != nil || strings.Count(string(data), hyprStartMarker) != 1 ||
					!strings.Contains(string(data), command) || !strings.HasPrefix(string(data), original) {
					t.Fatalf("unexpected config: %s, %v", data, err)
				}
			}
			if err := updateHyprlandAutostart(path, "", false); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != original {
				t.Fatalf("uninstall changed user config: %q, %v", got, err)
			}
			link := filepath.Join(t.TempDir(), name)
			if err := os.Symlink(path, link); err != nil {
				t.Fatal(err)
			}
			if err := updateHyprlandAutostart(link, "agentkey serve", true); err == nil {
				t.Fatal("managed symlink should be preserved")
			}
		})
	}
}

func TestLauncherMigratesToDataHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, data := range []string{"", filepath.Join(home, "custom")} {
		t.Setenv("XDG_DATA_HOME", data)
		if data == "" {
			data = filepath.Join(home, ".local", "share")
		}
		config := filepath.Join(home, ".config")
		name := "io.github.agent_key.Desktop.desktop"
		legacy := filepath.Join(config, "applications", name)
		if err := writeDesktopEntry(legacy, "/bin/agentkey", "open", false, true); err != nil {
			t.Fatal(err)
		}
		if err := writeLinuxLauncher(config, "/bin/agentkey", true); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(legacy); !os.IsNotExist(err) {
			t.Fatal("old launcher still present")
		}
		path := filepath.Join(data, "applications", name)
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		if err := writeLinuxLauncher(config, "", false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("launcher survived uninstall")
		}
	}
}
