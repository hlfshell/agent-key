package attention

import (
	"cmp"
	"slices"
	"strings"
)

type State string

const (
	Disconnected State = "disconnected"
	Idle         State = "idle"
	Working      State = "working"
	Waiting      State = "attention"
	Finished     State = "finished"
)

func (s State) Label() string {
	switch s {
	case Waiting:
		return "Needs attention"
	case Finished:
		return "Ready for next task"
	case Working:
		return "Working"
	case Idle:
		return "Idle"
	default:
		return "No agents connected"
	}
}

type Session struct {
	Event
	State State
}

func (s Session) Key() [3]string { return [3]string{s.Agent, s.Env, s.Session} }

func (s Session) Name() string {
	if title := strings.TrimSpace(s.Title); title != "" {
		return title
	}
	if project := s.Project(); project != "" {
		return project + " · " + shortID(s.Session)
	}
	return shortID(s.Session)
}

func shortID(id string) string {
	runes := []rune(id)
	if len(runes) > 12 {
		return string(runes[len(runes)-12:])
	}
	return id
}

func (s Session) AgentName() string {
	switch s.Agent {
	case "claude":
		return "Claude Code"
	case "opencode":
		return "OpenCode"
	default:
		return s.Agent
	}
}

func (q *Queue) track(id session, event Event) {
	current, present := q.sessions[id]
	if event.At.Before(current.At) || (!present && !event.At.After(q.ended[id])) {
		return
	}
	if event.Kind == "disconnect" {
		delete(q.sessions, id)
		return
	}
	if q.sessions == nil {
		q.sessions = make(map[session]Session)
	}
	if !present {
		current.State = Idle
	}
	current.Agent, current.Env, current.Session = event.Agent, event.Env, event.Session
	current.At = event.At
	if event.Cwd != "" {
		current.Cwd = event.Cwd
	}
	if event.Title != "" {
		current.Title = event.Title
	}
	if event.Console != nil {
		current.Console = event.Console
	}
	switch event.Kind {
	case "resume", "prepare", "ask", "fallback":
		current.State = Working
	case "finish":
		if current.State == Working {
			current.State = Finished
		}
	}
	q.sessions[id] = current
}

func (q *Queue) Dashboard() (State, []Session) {
	state := Disconnected
	rank := map[State]int{Disconnected: 0, Idle: 1, Working: 2, Finished: 3, Waiting: 4}
	waiting := make(map[session]Event)
	for _, a := range q.alerts {
		id := identity(a).session
		if _, present := waiting[id]; !present {
			waiting[id] = a
		}
	}
	rows := make([]Session, 0, len(q.sessions))
	for id, s := range q.sessions {
		if alert, ok := waiting[id]; ok {
			s.State = Waiting
			s.Kind, s.Request, s.Tool = alert.Kind, alert.Request, alert.Tool
		}
		if rank[s.State] > rank[state] {
			state = s.State
		}
		rows = append(rows, s)
	}
	slices.SortFunc(rows, func(a, b Session) int {
		x, y := a.Key(), b.Key()
		return cmp.Or(cmp.Compare(x[0], y[0]), cmp.Compare(x[1], y[1]), cmp.Compare(x[2], y[2]))
	})
	return state, rows
}

// NextSession keeps a stable cycling order even when the status of another
// session changes. Alerts stay eligible until the agent resolves them.
func NextSession(state State, rows []Session, previous [3]string) (Session, bool) {
	match := func(s Session) bool {
		return state != Waiting && state != Finished || s.State == state
	}
	first := -1
	seen := false
	for i, s := range rows {
		if match(s) {
			if first == -1 {
				first = i
			}
			if seen {
				return s, true
			}
		}
		seen = seen || s.Key() == previous
	}
	if first >= 0 {
		return rows[first], true
	}
	return Session{}, false
}
