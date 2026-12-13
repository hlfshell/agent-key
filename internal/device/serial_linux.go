package device

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

func connectLinux(ctx context.Context, name string, display Display) error {
	mode := &serial.Mode{
		BaudRate: 115200, InitialStatusBits: &serial.ModemOutputBits{DTR: true},
	}
	port, err := serial.Open(name, mode)
	// The tty can appear before udev applies its group permissions.
	deadline := time.Now().Add(time.Second)
	var portError *serial.PortError
	for errors.As(err, &portError) && portError.Code() == serial.PermissionDenied && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(125 * time.Millisecond):
		}
		port, err = serial.Open(name, mode)
	}
	if err != nil {
		return err
	}
	defer func() {
		// Drop stale LED commands so close can finish even if the USB
		// device stopped reading the output buffer.
		_ = port.ResetOutputBuffer()
		_ = port.Close()
	}()
	if err := port.SetReadTimeout(80 * time.Millisecond); err != nil {
		return err
	}
	return Run(ctx, port, name, display)
}

// Monitor reconnects after USB detach. An explicit port is useful for a stable
// /dev/serial/by-id path or a bench fixture.
func Monitor(ctx context.Context, display Display, preferred ...string) {
	for ctx.Err() == nil {
		status := "Waiting for NeoKey"
		var names []string
		if len(preferred) > 0 && preferred[0] != "" {
			names = preferred[:1]
		} else {
			ports, err := enumerator.GetDetailedPortsList()
			if err != nil {
				status = "USB enumeration: " + err.Error()
			}
			for _, port := range ports {
				if port.IsUSB && strings.EqualFold(port.VID, "239a") && strings.EqualFold(port.PID, "8100") {
					names = append(names, port.Name)
				}
			}
		}
		for _, name := range names {
			if err := connectLinux(ctx, name, display); err != nil && ctx.Err() == nil {
				status = fmt.Sprintf("%s: %v", name, err)
			}
		}
		if ctx.Err() != nil {
			return
		}
		display.Device(status)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}
