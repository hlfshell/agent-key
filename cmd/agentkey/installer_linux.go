package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

//go:embed installer/linux.py
var linuxInstallerScript string

type linuxInstallOptions struct {
	Agents  []string `json:"agents"`
	Startup bool     `json:"startup"`
}

func linuxInstaller(agents []string) (*linuxInstallOptions, bool, error) {
	if os.Getenv("AGENT_KEY_TEXT_INSTALL") == "1" || os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return nil, false, nil
	}
	// Keep automation noninteractive and leave its sign-in settings alone.
	if _, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS); err != nil {
		return nil, false, nil
	}
	payload, _ := json.Marshal(agents)
	cmd := exec.Command("python3", "-c", linuxInstallerScript)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	var exit *exec.ExitError
	if errors.Is(err, exec.ErrNotFound) || errors.As(err, &exit) && exit.ExitCode() == 3 {
		return nil, false, nil
	}
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return nil, true, err
	}
	var options linuxInstallOptions
	if err := json.Unmarshal(data, &options); err != nil {
		return nil, true, err
	}
	return &options, true, nil
}
