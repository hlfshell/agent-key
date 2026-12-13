// Linux test transport for the shipping adapter installer, decoder and attention queue.
// One process owns the queue. Each hook or plugin invocation starts a short-lived client.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	"agentkey/internal/attention"
	"agentkey/internal/device"
	"agentkey/internal/setup"
	"go.bug.st/serial"
)

type message struct {
	Command string
	Event   attention.Event
}

type transition struct {
	Kind    string
	Session string
	Request string
	Pending int
	LED     attention.State
}

type snapshot struct {
	Pending  int
	LED      attention.State
	Selected *attention.Session
	History  []transition
}

type display struct {
	mu   sync.Mutex
	q    attention.Queue
	last [3]string
}

func (d *display) LED() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	state, _ := d.q.Dashboard()
	return string(state)
}

func (d *display) Input(press bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	state, rows := d.q.Dashboard()
	if !press {
		fmt.Printf("%s: %d sessions\n", state.Label(), len(rows))
		return
	}
	if session, ok := attention.NextSession(state, rows, d.last); ok {
		d.last = session.Key()
		fmt.Printf("Selected %s (%s)\n", session.Name(), session.Env)
	}
}

func (*display) Device(status string) { fmt.Println(status) }

func connectBoard(name string, board *display) error {
	port, err := serial.Open(name, &serial.Mode{
		BaudRate:          115200,
		InitialStatusBits: &serial.ModemOutputBits{DTR: true},
	})
	if err != nil {
		return err
	}
	defer port.Close()
	if err := port.SetReadTimeout(80 * time.Millisecond); err != nil {
		return err
	}
	return device.Run(context.Background(), port, name, board)
}

func monitorBoard(name string, board *display) {
	var lastError string
	for {
		if err := connectBoard(name, board); err != nil && err.Error() != lastError {
			lastError = err.Error()
			fmt.Fprintf(os.Stderr, "NeoKey disconnected or unavailable: %v. Retrying.\n", err)
		}
		time.Sleep(time.Second)
	}
}

func serve(agent, file string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	target := setup.Target{Agent: agent, Env: "Docker/" + agent, File: file, Executable: exe}
	if err := setup.Apply(target, true); err != nil {
		return err
	}
	l, err := net.Listen("unix", os.Getenv("AGENT_KEY_TEST_SOCKET"))
	if err != nil {
		return err
	}
	defer l.Close()
	var board display
	q := &board.q
	serialName := os.Getenv("AGENT_KEY_TEST_SERIAL")
	if serialName != "" {
		go monitorBoard(serialName, &board)
	}
	var history []transition
	for {
		c, err := l.Accept()
		if err != nil {
			return err
		}
		c.SetDeadline(time.Now().Add(time.Second))
		var m message
		if err := json.NewDecoder(c).Decode(&m); err == nil {
			now := time.Now()
			board.mu.Lock()
			switch m.Command {
			case "event":
				if e := m.Event; e.Valid() {
					q.Apply(e, now)
					state, _ := q.Dashboard()
					history = append(history, transition{e.Kind, e.Session, e.Request, q.Pending(), state})
					if serialName != "" {
						fmt.Printf("%s %s (%s), LED %s\n", e.Kind, e.Cwd, e.Session, state)
					}
				}
				json.NewEncoder(c).Encode(true)
			case "status", "select":
				state, rows := q.Dashboard()
				s := snapshot{Pending: q.Pending(), LED: state, History: history}
				if m.Command == "select" {
					if session, ok := attention.NextSession(state, rows, board.last); ok {
						board.last = session.Key()
						s.Selected = &session
					}
				}
				json.NewEncoder(c).Encode(s)
			}
			board.mu.Unlock()
		}
		c.Close()
	}
}

func forward(agent, env string) {
	e, err := attention.Decode(agent, env, os.Stdin, time.Now())
	if err != nil {
		return
	}
	c, err := net.DialTimeout("unix", os.Getenv("AGENT_KEY_TEST_SOCKET"), 450*time.Millisecond)
	if err != nil {
		return
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(600 * time.Millisecond))
	if json.NewEncoder(c).Encode(message{"event", e}) == nil {
		var accepted bool
		json.NewDecoder(c).Decode(&accepted)
	}
}

func main() {
	if len(os.Args) == 4 {
		switch os.Args[1] {
		case "event":
			forward(os.Args[2], os.Args[3])
			return
		case "serve":
			if err := serve(os.Args[2], os.Args[3]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintln(os.Stderr, "usage: agentkey serve AGENT CONFIG_FILE | event AGENT ENVIRONMENT")
	os.Exit(2)
}
