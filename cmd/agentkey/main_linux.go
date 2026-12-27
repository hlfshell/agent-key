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
	"os/exec"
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
		args = []string{"open"}
	}
	switch args[0] {
	case "open":
		if _, err := linuxCall(linuxRequest{Command: "show"}); err == nil {
			return nil
		}
		// A user service can provide GTK dependencies missing from the
		// launcher environment. Let it own the process across reopens.
		if exec.Command("systemctl", "--user", "is-enabled", "--quiet", "agent-key.service").Run() == nil {
			if err := exec.Command("systemctl", "--user", "start", "agent-key.service").Run(); err != nil {
				return fmt.Errorf("start agent-key.service: %w", err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				_, err := linuxCall(linuxRequest{Command: "show"})
				if err == nil || time.Now().After(deadline) {
					return err
				}
				time.Sleep(75 * time.Millisecond)
			}
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := ensureLinuxHelper(exe, false); err != nil {
			return err
		}
		_, err = linuxCall(linuxRequest{Command: "show"})
		return err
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
			agents = []string{"claude", "opencode"}
			if args[0] == "uninstall" {
				agents = append(agents, "codex")
			}
		}
		install := args[0] == "install"
		return configureLinux(agents, install, len(args) == 1)
	case "event":
		if len(args) != 3 {
			return errors.New("usage: agentkey event HARNESS ENVIRONMENT")
		}
		e, err := attention.Decode(args[1], args[2], os.Stdin, time.Now())
		if err == nil {
			classifyCodexReview(&e)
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
			if command == "doctor" && status.Sessions > 0 {
				fmt.Printf("Window links: %d of %d sessions linked\n", status.Sessions-status.Unlinked, status.Sessions)
				if status.Unlinked > 0 {
					fmt.Println("Open the dashboard and select Choose window for unlinked sessions.")
				}
			}
			if status.Diagnostics != "" {
				fmt.Println("Dashboard:", status.Diagnostics)
			}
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
	var startup *bool
	if install {
		options, shown, err := linuxInstaller(agents)
		if err != nil {
			return err
		}
		if shown {
			if options == nil {
				return nil
			}
			agents, startup = options.Agents, &options.Startup
		}
	}
	if install && startup == nil {
		if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err == nil {
			enabled, err := askAutostart(bufio.NewReader(os.Stdin), "y")
			if err != nil {
				return err
			}
			startup = &enabled
		}
	}
	target, err := linuxInstalledExecutable()
	if err != nil {
		return err
	}
	if install {
		if err := deployLinuxBinary(exe, target); err != nil {
			return err
		}
	}
	var problems []error
	for _, agent := range agents {
		configTarget := setup.Target{Agent: agent, Env: "Linux", File: paths[agent], Executable: target}
		if err := setup.Apply(configTarget, install); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", agent, err))
			continue
		}
		if !install && target != exe {
			// Older installs could point hooks at the original executable.
			configTarget.Executable = exe
			if err := setup.Apply(configTarget, false); err != nil {
				problems = append(problems, err)
			}
		}
		fmt.Println(configTarget.File)
		if install && agent == "codex" {
			fmt.Println("Restart Codex, run /hooks and review and trust the agent-key hooks.")
		}
	}
	if !install {
		if allAgents {
			problems = append(problems, configureLinuxAutostart(config, target, false, false), writeLinuxLauncher(config, target, false))
		}
		return errors.Join(problems...)
	}
	problems = append(problems, writeLinuxLauncher(config, target, true))
	if startup != nil {
		problems = append(problems, configureLinuxAutostart(config, target, *startup, detectLinuxDesktop() == hyprland))
	}
	if err := ensureLinuxHelper(target, true); err != nil {
		problems = append(problems, err)
	} else {
		fmt.Println("agent-key is running from", target)
	}
	return errors.Join(problems...)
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
	timeout := 400 * time.Millisecond
	if req.Command == "doctor" {
		timeout = 5 * time.Second
	}
	conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(req); err != nil {
		return res, err
	}
	err = json.NewDecoder(io.LimitReader(conn, 16<<10)).Decode(&res)
	if err == nil && res.Error != "" {
		err = errors.New(strings.TrimSpace(res.Error))
	}
	return res, err
}
