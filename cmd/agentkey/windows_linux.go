package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type linuxWindow struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	App   string `json:"app"`
	PID   int    `json:"-"`
	birth string
}

type linuxDesktop string

const (
	hyprland linuxDesktop = "Hyprland"
	plasma   linuxDesktop = "KDE Plasma"
	gnome    linuxDesktop = "GNOME Wayland"
	x11      linuxDesktop = "X11"
)

func detectLinuxDesktop() linuxDesktop {
	if os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" {
		return hyprland
	}
	desktop := strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP"))
	if os.Getenv("XDG_SESSION_TYPE") == "wayland" || os.Getenv("WAYLAND_DISPLAY") != "" {
		switch {
		case strings.Contains(desktop, "kde"):
			return plasma
		case strings.Contains(desktop, "gnome"), strings.Contains(desktop, "ubuntu"):
			return gnome
		default:
			return "Window switching is unavailable on this Wayland compositor"
		}
	}
	if os.Getenv("DISPLAY") != "" {
		return x11
	}
	return "No graphical session detected"
}

func desktopCommand(ctx context.Context, tool string, args ...string) ([]byte, error) {
	program, err := exec.LookPath(tool)
	if err != nil {
		return nil, fmt.Errorf("window integration requires %s", tool)
	}
	out, err := exec.CommandContext(ctx, program, args...).Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return nil, fmt.Errorf("%s: %s", tool, strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("%s: %w", tool, err)
	}
	return out, nil
}

func windowBirth(pid int) string {
	if pid <= 0 {
		return ""
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ""
	}
	line := string(raw)
	end := strings.LastIndexByte(line, ')')
	if end < 0 {
		return ""
	}
	fields := strings.Fields(line[end+1:])
	if len(fields) > 19 {
		return fields[19]
	}
	return ""
}

func (d linuxDesktop) windows(ctx context.Context) ([]linuxWindow, error) {
	var rows []linuxWindow
	switch d {
	case hyprland:
		out, err := desktopCommand(ctx, "hyprctl", "-j", "clients")
		if err != nil {
			return nil, err
		}
		var clients []struct {
			Address, Title, Class string
			PID                   int
			Mapped                bool
		}
		if err := json.Unmarshal(out, &clients); err != nil {
			return nil, err
		}
		for _, c := range clients {
			if c.Mapped {
				rows = append(rows, linuxWindow{ID: c.Address, Title: c.Title, App: c.Class, PID: c.PID})
			}
		}
	case plasma:
		out, err := desktopCommand(ctx, "kdotool", "search", "--name", ".")
		if err != nil {
			return nil, err
		}
		ids := strings.Fields(string(out))
		args := make([]string, 0, len(ids)*4)
		for _, id := range ids {
			args = append(args, "getwindowpid", id, "getwindowname", id)
		}
		if len(args) != 0 {
			out, err = desktopCommand(ctx, "kdotool", args...)
			if err != nil {
				return nil, err
			}
			lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
			if len(lines) != 2*len(ids) {
				return nil, errors.New("unexpected list of windows from kdotool")
			}
			for i, id := range ids {
				pid, _ := strconv.Atoi(strings.TrimSpace(lines[2*i]))
				rows = append(rows, linuxWindow{ID: id, Title: lines[2*i+1], PID: pid})
			}
		}
	case gnome:
		out, err := gnomeWindows(ctx, "List")
		if err != nil {
			return nil, err
		}
		var response struct{ Data []string }
		if err := json.Unmarshal(out, &response); err != nil {
			return nil, err
		}
		if len(response.Data) != 1 {
			return nil, errors.New("unexpected window list from GNOME Window Calls")
		}
		var clients []struct {
			ID    uint32
			Title string
			App   string `json:"wm_class"`
			PID   int
		}
		if err := json.Unmarshal([]byte(response.Data[0]), &clients); err != nil {
			return nil, err
		}
		for _, c := range clients {
			rows = append(rows, linuxWindow{ID: strconv.FormatUint(uint64(c.ID), 10), Title: c.Title, App: c.App, PID: c.PID})
		}
	case x11:
		out, err := desktopCommand(ctx, "wmctrl", "-lpx")
		if err != nil {
			return nil, err
		}
		for _, line := range strings.Split(string(out), "\n") {
			// ID, desktop, PID, client machine, WM class, title.
			fields := strings.Fields(line)
			if len(fields) < 6 || fields[1] == "-1" {
				continue
			}
			pid, _ := strconv.Atoi(fields[2])
			rows = append(rows, linuxWindow{ID: fields[0], Title: strings.Join(fields[5:], " "), App: fields[4], PID: pid})
		}
	default:
		return nil, errors.New(string(d))
	}
	active := rows[:0]
	for _, w := range rows {
		w.birth = windowBirth(w.PID)
		if w.ID != "" && w.Title != "" && w.birth != "" {
			active = append(active, w)
		}
	}
	return active, nil
}

func gnomeWindows(ctx context.Context, method string, tail ...string) ([]byte, error) {
	args := []string{"--user", "--json=short", "call", "org.gnome.Shell", "/org/gnome/Shell/Extensions/Windows", "org.gnome.Shell.Extensions.Windows", method}
	out, err := desktopCommand(ctx, "busctl", append(args, tail...)...)
	if err != nil {
		return nil, fmt.Errorf("GNOME window switching requires the Window Calls extension: %w", err)
	}
	return out, nil
}

func (d linuxDesktop) focus(ctx context.Context, ref linuxWindow) error {
	rows, err := d.windows(ctx)
	if err != nil {
		return err
	}
	for _, w := range rows {
		if w.ID == ref.ID && w.PID == ref.PID && w.birth == ref.birth {
			switch d {
			case hyprland:
				return focusHyprland(ctx, w.ID)
			case plasma:
				_, err := desktopCommand(ctx, "kdotool", "windowactivate", w.ID)
				return err
			case gnome:
				_, err := gnomeWindows(ctx, "Activate", "u", w.ID)
				return err
			case x11:
				_, err := desktopCommand(ctx, "wmctrl", "-ia", w.ID)
				return err
			}
		}
	}
	return errors.New("the linked window closed or changed; choose its replacement")
}

func focusHyprland(ctx context.Context, id string) error {
	address, err := strconv.ParseUint(strings.TrimPrefix(id, "0x"), 16, 64)
	if err != nil || address == 0 {
		return errors.New("invalid Hyprland window address")
	}
	out, err := desktopCommand(ctx, "hyprctl", "dispatch", "focuswindow", "address:"+id)
	if err == nil && strings.TrimSpace(string(out)) == "ok" {
		return nil
	}
	// Newer Hyprland installs can use the Lua configuration manager.
	query := fmt.Sprintf(`for _, w in ipairs(hl.get_windows()) do
  if tonumber(w.address) == 0x%x then
    hl.dispatch(hl.dsp.focus({window = w}))
    return "agent-key-focused"
  end
end`, address)
	out, err = desktopCommand(ctx, "hyprctl", "eval", query)
	if err != nil {
		return err
	}
	if !strings.Contains(string(out), "agent-key-focused") {
		return fmt.Errorf("Hyprland did not activate the linked window: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
