package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"agentkey/internal/attention"
	"agentkey/internal/device"
	"agentkey/internal/lights"
	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

type request struct {
	Command string
	Event   attention.Event
}
type response struct {
	OK      bool
	Board   string
	Pending int
}

func pipeID() (string, *windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", nil, err
	}
	return `\\.\pipe\AgentKey-v1-` + u.User.Sid.String(), u.User.Sid, nil
}
func call(r request) (response, error) {
	var res response
	name, sid, err := pipeID()
	if err != nil {
		return res, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 450*time.Millisecond)
	defer cancel()
	c, err := winio.DialPipeContext(ctx, name)
	if err != nil {
		return res, err
	}
	defer c.Close()
	sd, err := windows.GetSecurityInfo(windows.Handle(c.(interface{ Fd() uintptr }).Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return res, err
	}
	owner, _, err := sd.Owner()
	if err != nil || !owner.Equals(sid) {
		return res, errors.New("unexpected helper pipe owner")
	}
	if err = c.SetDeadline(time.Now().Add(600 * time.Millisecond)); err != nil {
		return res, err
	}
	if err = json.NewEncoder(c).Encode(r); err != nil {
		return res, err
	}
	err = json.NewDecoder(io.LimitReader(c, 4096)).Decode(&res)
	if err == nil && !res.OK {
		err = errors.New("helper rejected request")
	}
	return res, err
}

type service struct {
	mu     sync.Mutex
	queue  attention.Queue
	board  string
	state  attention.State
	rows   []attention.Session
	last   [3]string
	panel  *panel
	lights lights.Config
	quiet  bool
}

func (s *service) LED() string { s.mu.Lock(); defer s.mu.Unlock(); return string(s.state) }
func (s *service) RGB() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	style := s.lights.States[s.state]
	if s.quiet {
		style.Effect = "off"
	}
	return s.lights.Frame(style)
}

func (s *service) toggleQuiet() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.quiet = !s.quiet
	if s.panel != nil {
		s.refresh()
	}
}
func (s *service) Device(v string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.board != v {
		s.board = v
		s.refresh()
	}
}

func (s *service) refresh() {
	s.state, s.rows = s.queue.Dashboard()
	s.panel.update(s.state, s.rows, s.board, s.quiet)
}
func (s *service) Input(press bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inputLocked(press)
}

func (s *service) inputLocked(press bool) {
	if press {
		mode := s.lights.States[s.state].Press
		if selected, ok := attention.NextSession(s.rows, mode, s.last); ok {
			s.last = selected.Key()
			s.panel.focus(selected)
			return
		}
	}
	s.panel.open()
}
func (s *service) handle(c net.Conn, cancel context.CancelFunc) {
	defer c.Close()
	c.SetDeadline(time.Now().Add(time.Second))
	var r request
	if json.NewDecoder(io.LimitReader(c, 256<<10)).Decode(&r) != nil {
		return
	}
	s.mu.Lock()
	valid := true
	now := time.Now()
	s.queue.Expire(now)
	switch r.Command {
	case "event":
		valid = r.Event.Valid()
		if valid {
			s.queue.Apply(r.Event, now)
		}
	case "demo":
		s.queue.Apply(attention.Event{Agent: "claude", Env: "Demo", Session: "agent-key-demo", Cwd: `C:\demo\robot-sim`, Kind: "resume", At: now}, now)
		s.queue.Apply(attention.Event{Agent: "claude", Env: "Demo", Session: "agent-key-demo", Cwd: `C:\demo\robot-sim`, Title: "agent-key test alert", Kind: "ask", At: now.Add(time.Nanosecond)}, now)
	case "clear":
		s.queue.Apply(attention.Event{Agent: "claude", Env: "Demo", Session: "agent-key-demo", Kind: "disconnect", At: now}, now)
	case "press", "touch":
		s.inputLocked(r.Command == "press")
	case "show":
		s.panel.open()
	case "status", "quit":
	default:
		valid = false
	}
	if r.Command == "event" && valid || r.Command == "demo" || r.Command == "clear" {
		s.refresh()
	}
	res := response{valid, s.board, s.queue.Pending()}
	s.mu.Unlock()
	json.NewEncoder(c).Encode(res)
	if r.Command == "quit" {
		cancel()
	}
}
func serve() error {
	name, sid, err := pipeID()
	if err != nil {
		return err
	}
	acl := fmt.Sprintf("O:%sD:P(A;;GA;;;%s)", sid.String(), sid.String())
	l, err := winio.ListenPipe(name, &winio.PipeConfig{SecurityDescriptor: acl})
	if err != nil {
		return err
	}
	defer l.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &service{board: "Looking for NeoKey", lights: lights.Defaults()}
	p, err := newPanel(s.toggleQuiet, cancel, func(key [3]string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.queue.Dismiss(key, time.Now()) {
			s.refresh()
		}
	})
	if err != nil {
		return err
	}
	defer p.close()
	s.mu.Lock()
	s.panel = p
	s.refresh()
	s.mu.Unlock()
	go device.Monitor(ctx, s)
	go func() {
		tick := time.NewTicker(time.Minute)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				l.Close()
				return
			case now := <-tick.C:
				s.mu.Lock()
				s.queue.Expire(now)
				s.refresh()
				s.mu.Unlock()
			}
		}
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go s.handle(c, cancel)
	}
}
