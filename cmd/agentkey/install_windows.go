package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"agentkey/internal/setup"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func installDir() (string, error) {
	local, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(local, "AgentKey"), nil
}

func loadTargets(dir string) ([]setup.Target, error) {
	data, err := os.ReadFile(filepath.Join(dir, "targets.json"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ts []setup.Target
	err = json.Unmarshal(data, &ts)
	return ts, err
}
func saveTargets(dir string, ts []setup.Target) error {
	data, err := json.MarshalIndent(ts, "", "  ")
	if err != nil {
		return err
	}
	return setup.AtomicWrite(filepath.Join(dir, "targets.json"), data)
}

func wsl(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wsl.exe", args...)
	b, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("wsl %s: %w", args[0], err)
	}
	if bytes.IndexByte(b, 0) >= 0 || bytes.HasPrefix(b, []byte{255, 254}) {
		units := make([]uint16, len(b)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(b[i*2:])
		}
		b = []byte(string(utf16.Decode(units)))
	}
	return strings.TrimRight(strings.TrimPrefix(string(b), "\ufeff"), "\r\n"), nil
}

func targets(exe, distro string, agents []string) ([]setup.Target, error) {
	env := "Windows"
	var claude, open string
	if distro == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		claude = fallbackEnv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
		open = fallbackEnv("OPENCODE_CONFIG_DIR", filepath.Join(fallbackEnv("XDG_CONFIG_HOME", filepath.Join(home, ".config")), "opencode"))
	} else {
		env = "WSL/" + distro
		run := func(args ...string) (string, error) {
			return wsl(append([]string{"-d", distro, "--cd", "/", "--exec"}, args...)...)
		}
		p, err := run("wslpath", "-a", "-u", exe)
		if err != nil {
			return nil, fmt.Errorf("%s cannot map the installed executable with wslpath: %w", distro, err)
		}
		probe, err := run(p, "probe")
		if err != nil || probe != "agent-key-v1" {
			return nil, fmt.Errorf("%s could not execute %q through WSL interop; enable Windows executable interoperability in this distro and rerun install", distro, p)
		}
		exe = p
		dirs, err := run("sh", "-lc", `printf '%s\n%s\n' "${CLAUDE_CONFIG_DIR:-$HOME/.claude}" "${OPENCODE_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/opencode}"`)
		if err != nil {
			return nil, err
		}
		parts := strings.Split(strings.ReplaceAll(dirs, "\r\n", "\n"), "\n")
		if len(parts) != 2 || !path.IsAbs(parts[0]) || !path.IsAbs(parts[1]) {
			return nil, fmt.Errorf("could not resolve absolute user config directories in %s", distro)
		}
		linuxDir := func(s string) string {
			return filepath.Join(`\\wsl.localhost`, distro, filepath.FromSlash(strings.TrimLeft(path.Clean(s), "/")))
		}
		claude, open = linuxDir(parts[0]), linuxDir(parts[1])
	}
	files := map[string]string{"claude": filepath.Join(claude, "settings.json"), "opencode": filepath.Join(open, "plugins", "agent-key.js")}
	var result []setup.Target
	for _, agent := range agents {
		result = append(result, setup.Target{Agent: agent, Env: env, File: files[agent], Executable: exe})
	}
	return result, nil
}

func startup(exe string, install bool) error {
	const run = `Software\Microsoft\Windows\CurrentVersion\Run`
	var k registry.Key
	var err error
	if install {
		k, _, err = registry.CreateKey(registry.CURRENT_USER, run, registry.QUERY_VALUE|registry.SET_VALUE)
	} else {
		k, err = registry.OpenKey(registry.CURRENT_USER, run, registry.QUERY_VALUE|registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
	}
	if err != nil {
		return err
	}
	defer k.Close()
	value := `"` + exe + `" serve`
	old, _, err := k.GetStringValue("AgentKey")
	if err == nil && old != value {
		return errors.New("another program owns the AgentKey startup entry")
	}
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	if install {
		return k.SetStringValue("AgentKey", value)
	}
	if err == nil {
		return k.DeleteValue("AgentKey")
	}
	return nil
}

func startHelper(exe string) error {
	if _, err := call(request{Command: "status"}); err == nil {
		return nil
	}
	cmd := exec.Command(exe, "serve")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Process.Release()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := call(request{Command: "status"}); err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("helper did not respond; run agentkey.exe doctor")
}

func placeHelper(exe string) error {
	src, err := os.Executable()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	old, err := os.ReadFile(exe)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if bytes.Equal(data, old) {
		return nil
	}
	if len(old) > 0 {
		if _, err := call(request{Command: "quit"}); err == nil {
			// Windows releases the executable after the process exits.
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if err = setup.AtomicWrite(exe, data); err == nil {
					return nil
				}
				if !errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
					return err
				}
				time.Sleep(100 * time.Millisecond)
			}
			return err
		}
	}
	return setup.AtomicWrite(exe, data)
}

func configure(install, textMode bool) error {
	_, sid, err := pipeID()
	if err != nil {
		return err
	}
	h, err := windows.CreateMutex(nil, false, wide(`Local\AgentKey-setup-`+sid.String()))
	if h != 0 {
		defer windows.CloseHandle(h)
	}
	if err != nil {
		return fmt.Errorf("installer lock: %w", err)
	}
	dir, err := installDir()
	if err != nil {
		return err
	}
	exe := filepath.Join(dir, "agentkey.exe")
	ts, err := loadTargets(dir)
	if err != nil {
		return err
	}
	if !install {
		var keep []setup.Target
		var problems []error
		for _, t := range ts {
			if err := setup.Apply(t, false); err != nil {
				keep = append(keep, t)
				problems = append(problems, err)
			}
		}
		if len(ts) > 0 {
			problems = append(problems, saveTargets(dir, keep))
		}
		problems = append(problems, startup(exe, false), windowsLauncher(exe, false))
		call(request{Command: "quit"})
		return errors.Join(problems...)
	}
	names := installedWSLDistributions()
	var options *windowsInstallOptions
	if !textMode {
		options, err = windowsInstaller(names)
		if err == nil && options == nil {
			return nil
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	if options == nil {
		options, err = windowsTextInstaller(names)
		if err != nil {
			return err
		}
	}
	agents, distros, autostart := options.Agents, options.Distros, options.Startup
	if len(agents) == 0 || len(distros) == 0 {
		return errors.New("choose at least one agent and one environment")
	}
	for _, distro := range distros {
		if distro != "" && !slices.Contains(names, distro) {
			return fmt.Errorf("unknown WSL distro %q", distro)
		}
	}
	for _, agent := range agents {
		if agent != "claude" && agent != "opencode" {
			return fmt.Errorf("unknown agent %q", agent)
		}
	}
	if err := placeHelper(exe); err != nil {
		return err
	}
	var problems []error
	installed := 0
	for _, distro := range distros {
		batch, err := targets(exe, distro, agents)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		for _, t := range batch {
			// Journal first so a failed or interrupted install can be retried or removed.
			if !slices.Contains(ts, t) {
				ts = append(ts, t)
				if err := saveTargets(dir, ts); err != nil {
					return err
				}
			}
			if err := setup.Apply(t, true); err != nil {
				problems = append(problems, err)
				continue
			}
			fmt.Printf("Installed %s for %s in %s\n", t.Agent, t.Env, t.File)
			installed++
		}
	}
	if installed > 0 {
		if err := startHelper(exe); err != nil {
			return errors.Join(append(problems, err)...)
		}
		if err := startup(exe, autostart); err != nil {
			problems = append(problems, fmt.Errorf("sign-in startup: %w", err))
		} else if autostart {
			fmt.Println("agent-key will start at Windows sign-in.")
		} else {
			fmt.Println("agent-key sign-in startup is disabled.")
		}
		if err := windowsLauncher(exe, true); err != nil {
			problems = append(problems, fmt.Errorf("Start menu shortcut: %w", err))
		}
		if _, err := call(request{Command: "show"}); err != nil {
			return errors.Join(append(problems, err)...)
		}
		fmt.Println("agent-key is running. Restart the selected agent sessions. Run agentkey.exe demo for a test alert.")
	}
	return errors.Join(problems...)
}

func installedWSLDistributions() []string {
	available, err := wsl("--list", "--quiet")
	if err != nil {
		return nil
	}
	var names []string
	for _, line := range strings.Split(available, "\n") {
		name := strings.TrimSpace(line)
		if name != "" && name != "docker-desktop" && name != "docker-desktop-data" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

func windowsTextInstaller(names []string) (*windowsInstallOptions, error) {
	reader := bufio.NewReader(os.Stdin)
	choice, err := ask(reader, "Agents (claude, opencode, or both)?", "both")
	if err != nil {
		return nil, err
	}
	options := &windowsInstallOptions{Agents: []string{"claude", "opencode"}}
	if choice != "both" {
		options.Agents = []string{strings.ToLower(choice)}
	}
	nativeDefault := "n"
	if len(names) == 0 {
		nativeDefault = "y"
	}
	native, err := ask(reader, "Install for native Windows (y/n)?", nativeDefault)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(native) {
	case "y", "yes":
		options.Distros = append(options.Distros, "")
	case "n", "no":
	default:
		return nil, errors.New("choose y or n")
	}
	if len(names) != 0 {
		fmt.Println("Available WSL distros:", strings.Join(names, ", "))
		selected, err := ask(reader, "WSL distro names (comma separated), all, or none?", "all")
		if err != nil {
			return nil, err
		}
		switch strings.ToLower(selected) {
		case "all":
			options.Distros = append(options.Distros, names...)
		case "none":
		default:
			for _, name := range strings.Split(selected, ",") {
				options.Distros = append(options.Distros, strings.TrimSpace(name))
			}
		}
	}
	options.Startup, err = askAutostart(reader, "y")
	return options, err
}
