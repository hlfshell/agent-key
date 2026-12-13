package device

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unsafe"

	"go.bug.st/serial/enumerator"
	"golang.org/x/sys/windows"
)

type port windows.Handle

func (p port) Read(buf []byte) (int, error) {
	var n uint32
	err := windows.ReadFile(windows.Handle(p), buf, &n, nil)
	return int(n), err
}
func (p port) Write(buf []byte) (int, error) {
	var n uint32
	err := windows.WriteFile(windows.Handle(p), buf, &n, nil)
	return int(n), err
}

func connect(ctx context.Context, name string, ui Display) error {
	path, err := windows.UTF16PtrFromString(`\\.\` + name)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	var config windows.DCB
	config.DCBlength = uint32(unsafe.Sizeof(config))
	if err := windows.GetCommState(h, &config); err != nil {
		return err
	}
	config.BaudRate = 115200
	config.ByteSize, config.Parity, config.StopBits = 8, 0, 0
	config.Flags = 0x11 // fBinary | DTR_CONTROL_ENABLE; CDC connected requires DTR.
	if err := windows.SetCommState(h, &config); err != nil {
		return err
	}
	timeout := windows.CommTimeouts{ReadIntervalTimeout: 0xffffffff, ReadTotalTimeoutMultiplier: 0xffffffff, ReadTotalTimeoutConstant: 80, WriteTotalTimeoutConstant: 500}
	if err := windows.SetCommTimeouts(h, &timeout); err != nil {
		return err
	}
	if err := windows.PurgeComm(h, windows.PURGE_RXCLEAR|windows.PURGE_TXCLEAR); err != nil {
		return err
	}
	return Run(ctx, port(h), name, ui)
}

func Monitor(ctx context.Context, ui Display) {
	for ctx.Err() == nil {
		status := "Waiting for NeoKey (239A:8100)"
		ports, err := enumerator.GetDetailedPortsList()
		if err != nil {
			status = "COM enumeration: " + err.Error()
		}
		for _, p := range ports {
			if p.IsUSB && strings.EqualFold(p.VID, "239A") && strings.EqualFold(p.PID, "8100") {
				if err := connect(ctx, p.Name, ui); err != nil {
					status = fmt.Sprintf("%s: %v", p.Name, err)
				}
			}
		}
		ui.Device(status)
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
}
