package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"agentkey/internal/attention"
	"agentkey/internal/setup"
	"golang.org/x/sys/unix"
)

func main() {
	if err := runLinux(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "agentkey:", err)
		os.Exit(1)
	}
}

func runLinux(args []string) error {
	if len(args) == 0 {
		args = []string{"show"}
	}
	switch args[0] {
	case "serve":
		options := flag.NewFlagSet("serve", flag.ContinueOnError)
		port := options.String("port", "", "override the detected NeoKey serial path")
		if err := options.Parse(args[1:]); err != nil {
			return err
		}
		if options.NArg() != 0 {
			return errors.New("serve accepts only --port")
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serveLinux(ctx, *port)
	case "install", "uninstall":
		agents := args[1:]
		if len(agents) == 0 {
			agents = []string{"codex", "claude", "opencode"}
		}
		install := args[0] == "install"
		return configureLinux(agents, install, len(args) == 1)
	case "event":
		if len(args) != 3 {
			return errors.New("usage: agentkey event HARNESS ENVIRONMENT")
		}
		e, err := attention.Decode(args[1], args[2], os.Stdin, time.Now())
		if err == nil {
			// Hook failures must not interfere with the agent's permission flow.
			_, _ = linuxCall(linuxRequest{Command: "event", Event: e})
		}
		return nil
	case "doctor", "show", "demo":
		command := args[0]
		if command == "demo" && len(args) == 2 && (args[1] == "clear" || args[1] == "touch" || args[1] == "press") {
			command = args[1]
		} else if len(args) != 1 {
			return fmt.Errorf("usage: agentkey %s%s", command, map[string]string{"demo": " [touch | press | clear]"}[command])
		}
		status, err := linuxCall(linuxRequest{Command: command})
		if err != nil {
			return fmt.Errorf("helper unavailable (%w). Start agentkey serve first", err)
		}
		if command == "show" {
			fmt.Println(status.URL)
		} else {
			fmt.Printf("%s · %s · %d waiting request(s)\n", status.Board, status.State.Label(), status.Pending)
			fmt.Println("Window integration:", status.Desktop)
		}
		return nil
	default:
		return errors.New("usage: agentkey serve | install [codex claude opencode] | uninstall [codex claude opencode] | show | doctor | demo [clear]")
	}
}

func configureLinux(agents []string, install, allAgents bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	paths := map[string]string{
		"codex":    filepath.Join(fallbackEnv("CODEX_HOME", filepath.Join(home, ".codex")), "hooks.json"),
		"claude":   filepath.Join(fallbackEnv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude")), "settings.json"),
		"opencode": filepath.Join(fallbackEnv("OPENCODE_CONFIG_DIR", filepath.Join(config, "opencode")), "plugins", "agent-key.js"),
	}
	for _, agent := range agents {
		if paths[agent] == "" {
			return fmt.Errorf("unknown agent %q; use codex, claude or opencode", agent)
		}
		if !filepath.IsAbs(paths[agent]) {
			return fmt.Errorf("%s configuration path must be absolute", agent)
		}
	}
	var problems []error
	for _, agent := range agents {
		target := setup.Target{Agent: agent, Env: "Linux", File: paths[agent], Executable: exe}
		if err := setup.Apply(target, install); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", agent, err))
			continue
		}
		fmt.Println(target.File)
		if install && agent == "codex" {
			fmt.Println("Restart Codex, run /hooks and review and trust the agent-key hooks.")
		}
	}
	if err := errors.Join(problems...); err != nil {
		return err
	}
	if !install {
		if allAgents {
			return configureLinuxAutostart(config, exe, false, false)
		}
		return nil
	}
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
		return nil // Leave sign-in settings alone when install is scripted.
	}
	defaultAnswer := "n"
	if data, err := os.ReadFile(autostartEntry(config)); err == nil && strings.Contains(string(data), "\n"+autostartOwner) {
		defaultAnswer = "y"
	}
	enabled, err := askAutostart(bufio.NewReader(os.Stdin), defaultAnswer)
	if err != nil {
		return err
	}
	return configureLinuxAutostart(config, exe, enabled, detectLinuxDesktop() == hyprland)
}

func linuxDirectory() (string, error) {
	root := os.Getenv("XDG_RUNTIME_DIR")
	if root == "" {
		root = os.Getenv("XDG_STATE_HOME")
		if root == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			root = filepath.Join(home, ".local", "state")
		}
	}
	if !filepath.IsAbs(root) {
		return "", errors.New("agent-key runtime/state directory must be absolute")
	}
	return filepath.Join(root, "agent-key"), nil
}

func linuxCall(req linuxRequest) (linuxResponse, error) {
	var res linuxResponse
	dir, err := linuxDirectory()
	if err != nil {
		return res, err
	}
	conn, err := net.DialTimeout("unix", filepath.Join(dir, "events.sock"), 200*time.Millisecond)
	if err != nil {
		return res, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(400 * time.Millisecond))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return res, err
	}
	err = json.NewDecoder(io.LimitReader(conn, 16<<10)).Decode(&res)
	if err == nil && res.Error != "" {
		err = errors.New(strings.TrimSpace(res.Error))
	}
	return res, err
}
