package main

import (
	"bufio"
	"fmt"
	"os"
	"time"

	"agentkey/internal/attention"
	"golang.org/x/sys/windows"
)

func run(args []string) error {
	if len(args) == 0 {
		return configure(true)
	}
	switch args[0] {
	case "install":
		return configure(true)
	case "uninstall":
		return configure(false)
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
		fmt.Printf("Helper running. %s. Unacknowledged alerts: %d\n", res.Board, res.Pending)
		return nil
	default:
		return fmt.Errorf("usage: agentkey.exe [install | uninstall | show | doctor | demo]")
	}
}

func main() {
	err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if len(os.Args) == 1 {
		fmt.Print("Press Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}
