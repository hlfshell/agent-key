package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"agentkey/internal/setup"
)

const autostartOwner = "X-Agent-Key-Managed=true\n"

func autostartEntry(config string) string {
	return filepath.Join(config, "autostart", "io.github.agent_key.Desktop.desktop")
}

func writeAutostartEntry(path, executable string, enabled bool) error {
	return writeDesktopEntry(path, executable, "serve", true, enabled)
}

func writeLinuxLauncher(config, executable string, enabled bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(home, ".local", "share")
	}
	const name = "io.github.agent_key.Desktop.desktop"
	path := filepath.Join(data, "applications", name)
	if err := writeDesktopEntry(path, executable, "open", false, enabled); err != nil {
		return err
	}
	// Earlier versions put the launcher under XDG_CONFIG_HOME.
	legacy := filepath.Join(config, "applications", name)
	if legacy != path {
		if old, err := os.Stat(legacy); err == nil {
			if current, err := os.Stat(path); err == nil && os.SameFile(old, current) {
				return nil
			}
			return writeDesktopEntry(legacy, "", "open", false, false)
		}
	}
	return nil
}

func writeDesktopEntry(path, executable, mode string, hidden, enabled bool) error {
	if enabled && strings.ContainsAny(executable, "\r\n") {
		return errors.New("the executable path contains a line break")
	}
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("preserving existing startup entry %s", path)
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if !bytes.Contains(data, []byte("\n"+autostartOwner)) {
			return fmt.Errorf("preserving existing startup entry %s", path)
		}
		if !enabled {
			return os.Remove(path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if !enabled {
		return nil
	}
	// Exec quoting has two layers: desktop entry string escaping and argument quoting.
	arg := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$", "`", "\\`", "%", "%%").Replace(executable)
	arg = strings.ReplaceAll(arg, "\\", "\\\\")
	// GIO resolves the first word before expanding %%, so use env as the launcher.
	value := "[Desktop Entry]\nType=Application\nName=agent-key\nExec=env \"" + arg + "\" " + mode + "\n" +
		"Terminal=false\n" + fmt.Sprintf("NoDisplay=%t\n", hidden) + autostartOwner
	return setup.AtomicWrite(path, []byte(value))
}

const hyprStartMarker = ">>> agent-key autostart >>>"
const hyprEndMarker = "<<< agent-key autostart <<<"

func updateHyprlandAutostart(path, command string, enabled bool) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && !enabled {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		if !enabled {
			return nil
		}
		return fmt.Errorf("%s is managed externally", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	prefix, line := "# ", "exec-once = "+command
	if filepath.Ext(path) == ".lua" {
		prefix, line = "-- ", "hl.on(\"hyprland.start\", function() hl.exec_cmd("+strconv.Quote(command)+") end)"
	}
	lines := strings.SplitAfter(string(data), "\n")
	start, end := -1, -1
	for i, line := range lines {
		switch strings.TrimRight(line, "\r\n") {
		case prefix + hyprStartMarker:
			if start >= 0 {
				return fmt.Errorf("duplicate agent-key block in %s", path)
			}
			start = i
		case prefix + hyprEndMarker:
			if end >= 0 {
				return fmt.Errorf("duplicate agent-key block in %s", path)
			}
			end = i
		}
	}
	if (start >= 0) != (end >= 0) || end < start {
		return fmt.Errorf("incomplete agent-key block in %s", path)
	}
	next := string(data)
	block := ""
	if enabled {
		block = prefix + hyprStartMarker + "\n" + line + "\n" + prefix + hyprEndMarker + "\n"
	}
	if start >= 0 {
		next = strings.Join(lines[:start], "") + block + strings.Join(lines[end+1:], "")
	} else if enabled {
		if next != "" && !strings.HasSuffix(next, "\n") {
			next += "\n"
		}
		next += block
	}
	if next == string(data) {
		return nil
	}
	return setup.AtomicWrite(path, []byte(next))
}

func configureLinuxAutostart(config, executable string, enabled, isHyprland bool) error {
	if enabled && strings.ContainsAny(executable, "\r\n") {
		return errors.New("the executable path contains a line break")
	}
	entry := autostartEntry(config)
	if err := writeAutostartEntry(entry, executable, enabled); err != nil {
		return err
	}
	hyprConf := filepath.Join(config, "hypr", "hyprland.conf")
	hyprLua := filepath.Join(config, "hypr", "hyprland.lua")
	if !enabled {
		return errors.Join(updateHyprlandAutostart(hyprConf, "", false), updateHyprlandAutostart(hyprLua, "", false))
	}
	fmt.Println("Sign-in startup enabled in", entry)
	if !isHyprland || exec.Command("systemctl", "--user", "is-active", "--quiet", "xdg-desktop-autostart.target").Run() == nil {
		return nil
	}

	command := "'" + strings.ReplaceAll(executable, "'", "'\"'\"'") + "' serve"
	conf := hyprConf
	_, luaErr := os.Lstat(hyprLua)
	_, confErr := os.Lstat(hyprConf)
	switch {
	case luaErr == nil && errors.Is(confErr, os.ErrNotExist):
		conf = hyprLua
	case confErr == nil && errors.Is(luaErr, os.ErrNotExist) && !strings.ContainsAny(command, "#$\\"):
		// Hyprlang interprets these characters before invoking the shell.
	default:
		fmt.Println("Hyprland config was left alone. If your session does not run XDG autostart, add this command to its startup configuration:", command)
		return nil
	}
	if err := updateHyprlandAutostart(conf, command, true); err != nil {
		fmt.Println("Could not enable native Hyprland startup:", err)
		fmt.Println("If your session does not run XDG autostart, add this command to its startup configuration:", command)
		return nil
	}
	fmt.Println("Hyprland sign-in startup enabled in", conf)
	return nil
}
