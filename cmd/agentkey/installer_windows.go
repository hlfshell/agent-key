package main

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os/exec"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

//go:embed installer/windows.ps1
var windowsInstallerScript string

type windowsInstallOptions struct {
	Agents  []string `json:"agents"`
	Distros []string `json:"distros"`
	Startup bool     `json:"startup"`
}

func windowsInstaller(names []string) (*windowsInstallOptions, error) {
	payload, err := json.Marshal(struct {
		Distros []string `json:"distros"`
	}{names})
	if err != nil {
		return nil, err
	}
	words := utf16.Encode([]rune(windowsInstallerScript))
	script := make([]byte, len(words)*2)
	for i, value := range words {
		binary.LittleEndian.PutUint16(script[i*2:], value)
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-STA", "-EncodedCommand", base64.StdEncoding.EncodeToString(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Stdin = bytes.NewReader(payload)
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("open the setup window: %w", err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var options windowsInstallOptions
	if err := json.Unmarshal(bytes.TrimSpace(data), &options); err != nil {
		return nil, fmt.Errorf("read setup choices: %w", err)
	}
	return &options, nil
}
