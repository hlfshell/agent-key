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
	const helloInterval = 250 * time.Millisecond
	deadline := time.Now().Add(2 * time.Second)
	var nextHello time.Time
	var sent time.Time
	var state string
	capable, supportsCapabilities := ui.(interface{ RGBSupport(bool) })
	if supportsCapabilities {
		capable.RGBSupport(false)
		defer capable.RGBSupport(false)
	}
	ready := false
	connected := false
	dashboard := false
	rgb := false
	var buf [64]byte
	var line []byte
	overflow := false
	for ctx.Err() == nil {
		now := time.Now()
		if now.After(deadline) {
			if ready {
				return errors.New("NeoKey stopped acknowledging LED commands")
			}
			return errors.New("NeoKey did not answer the USB handshake")
		}
		if !ready && !now.Before(nextHello) {
			if err := send("hello"); err != nil {
				return err
			}
			nextHello = now.Add(helloInterval)
		}
		if ready {
			desired := ui.LED()
			if rgb {
				if lights, ok := ui.(interface{ RGB() string }); ok {
					if frame := lights.RGB(); frame != "" {
						desired = frame
					}
				}
			}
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
						deadline = time.Now().Add(3500 * time.Millisecond)
					}
					// Each hello puts the key back into idle, including retries.
					sent = time.Time{}
				case "AK1 alive":
					if !sent.IsZero() {
						if !connected {
							connected = true
							ui.Device("Connected on " + name)
						}
						deadline = time.Now().Add(3500 * time.Millisecond)
					}
				case "AK1 dashboard":
					dashboard = ready
				case "AK1 rgb":
					if !ready {
						break
					}
					if supportsCapabilities {
						capable.RGBSupport(true)
					}
					rgb = true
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
