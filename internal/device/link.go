// Package device owns one CDC connection at a time. Session data never crosses USB.
package device

import (
	"context"
	"errors"
	"io"
	"time"
)

type Display interface {
	LED() string
	Input(press bool)
	Device(status string)
}

// Run expects a port with bounded reads (0,nil on timeout) and writes.
func Run(ctx context.Context, port io.ReadWriter, name string, ui Display) error {
	send := func(s string) error {
		frame := "AK1 " + s + "\n"
		n, err := io.WriteString(port, frame)
		if err == nil && n != len(frame) {
			return io.ErrShortWrite
		}
		return err
	}
	if err := send("hello"); err != nil {
		return err
	}
	deadline := time.Now().Add(2 * time.Second)
	var sent time.Time
	var state string
	ready := false
	dashboard := false
	var buf [64]byte
	var line []byte
	overflow := false
	for ctx.Err() == nil {
		if time.Now().After(deadline) {
			return errors.New("NeoKey handshake or heartbeat timed out")
		}
		if ready {
			desired := ui.LED()
			if !dashboard {
				switch desired {
				case "disconnected", "working":
					desired = "idle"
				case "finished":
					desired = "done"
				}
			}
			if desired != state || time.Since(sent) >= time.Second {
				if err := send(desired); err != nil {
					return err
				}
				sent = time.Now()
				state = desired
			}
		}
		n, err := port.Read(buf[:])
		if err != nil {
			return err
		}
		for _, c := range buf[:n] {
			if c != '\n' {
				if len(line) < 32 {
					line = append(line, c)
				} else {
					overflow = true
				}
				continue
			}
			if !overflow {
				switch string(line) {
				case "AK1 ready":
					if !ready {
						ready = true
						ui.Device("Connected on " + name)
					}
					deadline = time.Now().Add(3500 * time.Millisecond)
				case "AK1 alive":
					if ready {
						deadline = time.Now().Add(3500 * time.Millisecond)
					}
				case "AK1 dashboard":
					dashboard = true
				case "AK1 press", "AK1 touch":
					if ready {
						ui.Input(string(line) == "AK1 press")
					}
				}
			}
			line = line[:0]
			overflow = false
		}
	}
	return ctx.Err()
}
