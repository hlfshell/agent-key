package main

import (
	"fmt"
	"os"
	"time"
	"unsafe"

	"agentkey/internal/attention"
	"golang.org/x/sys/windows"
)

func run(args []string) error {
	if len(args) == 0 {
		return configure(true, false)
	}
	switch args[0] {
	case "install":
		return configure(true, len(args) == 2 && args[1] == "--text")
	case "uninstall":
		return configure(false, false)
	case "open":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if err := startHelper(exe); err != nil {
			return err
		}
		_, err = call(request{Command: "show"})
		return err
	case "probe":
		fmt.Println("agent-key-v1")
		return nil
	case "show":
		_, err := call(request{Command: "show"})
		return err
	case "serve":
		windows.NewLazySystemDLL("kernel32.dll").NewProc("FreeConsole").Call()
		return serve()
	case "event":
		if len(args) == 3 {
			if e, err := attention.Decode(args[1], args[2], os.Stdin, time.Now()); err == nil {
				if e.Env == "Windows" && e.Kind != "disconnect" {
					e.Console = callerConsole()
				}
				call(request{Command: "event", Event: e})
			}
		}
		return nil
	case "doctor", "demo":
		command := "status"
		if args[0] == "demo" {
			command = "demo"
			if len(args) > 1 {
				if len(args) != 2 || (args[1] != "touch" && args[1] != "press" && args[1] != "clear") {
					return fmt.Errorf("usage: agentkey.exe demo [touch | press | clear]")
				}
				command = args[1]
			}
		}
		res, err := call(request{Command: command})
		if err != nil {
			return fmt.Errorf("helper unavailable (%w); run agentkey.exe install", err)
		}
		fmt.Printf("Helper running. %s. Waiting requests: %d\n", res.Board, res.Pending)
		return nil
	default:
		return fmt.Errorf("usage: agentkey.exe [install [--text] | uninstall | open | show | doctor | demo]")
	}
}

func main() {
	err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if err != nil && len(os.Args) == 1 {
		user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(err.Error()))), uintptr(unsafe.Pointer(wide("agent-key setup"))), 0x10)
	}
	if err != nil {
		os.Exit(1)
	}
}
