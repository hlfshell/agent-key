package main

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func linuxInstalledExecutable() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	dir := fallbackEnv("AGENT_KEY_INSTALL_DIR", filepath.Join(home, ".local", "bin"))
	if !filepath.IsAbs(dir) {
		return "", errors.New("AGENT_KEY_INSTALL_DIR must be absolute")
	}
	return filepath.Join(dir, "agentkey"), nil
}

func deployLinuxBinary(source, target string) error {
	if source == target {
		return nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(target); err == nil && bytes.Equal(data, old) {
		return nil
	}
	if info, err := os.Lstat(target); err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("preserving managed binary %s; use AGENT_KEY_INSTALL_DIR to install elsewhere", target)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".agentkey-install-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		return err
	}
	if err := file.Chmod(0755); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	// Replacing the inode also works while the old executable is running.
	return os.Rename(file.Name(), target)
}

func stopLinuxHelper() error {
	if _, err := linuxCall(linuxRequest{Command: "quit"}); err == nil {
		return nil
	}
	// Releases through 1.0.2 only expose quit through their dashboard API.
	legacy, err := linuxCall(linuxRequest{Command: "show"})
	if err != nil {
		return err
	}
	address, err := url.Parse(legacy.URL)
	if err != nil || address.Scheme != "http" || address.Hostname() != "127.0.0.1" || address.Fragment == "" {
		return errors.New("could not identify the existing agent-key dashboard")
	}
	token := address.Fragment
	address.Fragment = ""
	address.Path = "/api/action"
	req, err := http.NewRequest(http.MethodPost, address.String(), strings.NewReader(`{"kind":"quit"}`))
	if err != nil {
		return err
	}
	req.Header.Set("X-Agent-Key", token)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Transport:     &http.Transport{}, // Loopback only, independent of proxy settings.
		Timeout:       2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("existing helper refused to quit (%s)", res.Status)
	}
	return nil
}

func linuxHelperUses(target string, status linuxResponse) bool {
	if status.PID <= 0 {
		return false
	}
	installed, err := os.Stat(target)
	if err != nil {
		return false
	}
	running, err := os.Stat(fmt.Sprintf("/proc/%d/exe", status.PID))
	return err == nil && os.SameFile(installed, running)
}

func ensureLinuxHelper(exe string, replace bool) error {
	status, err := linuxCall(linuxRequest{Command: "status"})
	port := status.Port
	if err == nil && (!replace || linuxHelperUses(exe, status)) {
		return nil
	}
	if err == nil {
		if err := stopLinuxHelper(); err != nil {
			return fmt.Errorf("stop the previous agent-key helper: %w", err)
		}
		deadline := time.Now().Add(4 * time.Second)
		for {
			status, err = linuxCall(linuxRequest{Command: "status"})
			if err != nil {
				break
			}
			if linuxHelperUses(exe, status) {
				return nil
			}
			if time.Now().After(deadline) {
				return errors.New("the previous agent-key helper is still running")
			}
			time.Sleep(75 * time.Millisecond)
		}
	}

	deadline := time.Now().Add(5 * time.Second)
	var exited <-chan struct{}
	for time.Now().Before(deadline) {
		if status, err := linuxCall(linuxRequest{Command: "status"}); err == nil && (!replace || linuxHelperUses(exe, status)) {
			return nil
		}
		if exited != nil {
			select {
			case <-exited:
				exited = nil
			default:
			}
		}
		if exited == nil {
			cmd := exec.Command(exe, "serve")
			if port != "" {
				cmd.Args = append(cmd.Args, "--port", port)
			}
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := cmd.Start(); err != nil {
				return err
			}
			done := make(chan struct{})
			exited = done
			go func() {
				_ = cmd.Wait()
				close(done)
			}()
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("the installed agent-key helper did not start")
}
