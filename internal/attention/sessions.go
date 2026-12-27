package attention

import (
	"cmp"
	"slices"
	"strings"
	"time"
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
	Since time.Time
}

func (s Session) Key() [3]string { return [3]string{s.Agent, s.Env, s.Session} }

func (s Session) ParentKey() [3]string {
	return [3]string{s.Agent, s.Env, s.Parent}
}

func (s Session) Name() string {
	if title := strings.TrimSpace(s.Title); title != "" {
		return title
	}
	if project := s.Project(); project != "" {
		return project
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
	case "codex":
		return "Codex"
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
	if event.Parent != "" {
		current.Parent = event.Parent
	}
	if event.Cwd != "" {
		current.Cwd = event.Cwd
	}
	if event.Title != "" {
		current.Title = event.Title
	}
	if event.Console != nil {
		current.Console = event.Console
	}
	before := current.State
	switch event.Kind {
	case "reply":
		// A helper started mid-turn can receive PostToolUse first.
		if event.Agent == "codex" && current.State == Idle {
			current.State = Working
		}
	case "update":
		if event.Agent == "codex" {
			current.State = Working
		}
	case "resume", "prepare", "ask", "fallback":
		current.State = Working
	case "finish":
		if current.State == Working {
			current.State = Finished
		}
	}
	if !present || current.State != before {
		current.Since = event.At
	}
	q.sessions[id] = current
}

// Parent returns the tracked parent in the same agent and environment.
func (q *Queue) Parent(row Session) (Session, bool) {
	parent, ok := q.sessions[session{row.Agent, row.Env, row.Parent}]
	return parent, ok
}

func (q *Queue) Dashboard() (State, []Session) {
	state := Disconnected
	rank := map[State]int{Disconnected: 0, Idle: 1, Working: 2, Finished: 3, Waiting: 4}
	waiting := make(map[session]Event)
	for _, a := range q.alerts {
		id := identity(a).session
		if existing, present := waiting[id]; !present || existing.IsQuestion() && !a.IsQuestion() {
			waiting[id] = a
		}
	}
	rows := make([]Session, 0, len(q.sessions))
	for id, s := range q.sessions {
		if alert, ok := waiting[id]; ok {
			s.State, s.Since = Waiting, alert.At
			s.Kind, s.Request, s.Tool = alert.Kind, alert.Request, alert.Tool
		}
		_, parentTracked := q.sessions[session{s.Agent, s.Env, s.Parent}]
		// A completed child is not a completed job while its parent is tracked.
		if rank[s.State] > rank[state] && !(s.State == Finished && parentTracked) {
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

// NextSession wraps within the configured press order. If the previous
// session left that order, start again with the highest priority session.
func NextSession(rows []Session, mode string, previous [3]string) (Session, bool) {
	order := pressOrder(rows, mode)
	if len(order) == 0 {
		return Session{}, false
	}
	for i, row := range order {
		if row.Key() == previous {
			return order[(i+1)%len(order)], true
		}
	}
	return order[0], true
}

func (a Event) IsQuestion() bool {
	switch a.Tool {
	case "Question", "AskUserQuestion", "request_user_input", "request_user_input_async", "RequestUserInput":
		return true
	}
	return false
}

func (s Session) AlertLabel() string {
	if s.State == Waiting {
		if s.IsQuestion() {
			return "Question waiting"
		}
		return "Permission requested"
	}
	return s.State.Label()
}

// pressOrder gives permissions, questions, and ready sessions priority in
// that order, retaining the dashboard's stable order within each category.
func pressOrder(rows []Session, mode string) []Session {
	var order []Session
	tracked := make(map[[3]string]bool, len(rows))
	for _, row := range rows {
		tracked[row.Key()] = true
	}
	switch mode {
	case "all":
		for _, row := range rows {
			if !tracked[row.ParentKey()] || row.State == Waiting {
				order = append(order, row)
			}
		}
		return order
	case "waiting", "priority":
		for _, question := range []bool{false, true} {
			for _, row := range rows {
				if row.State == Waiting && row.IsQuestion() == question {
					order = append(order, row)
				}
			}
		}
		if mode == "waiting" {
			return order
		}
	case "finished":
	default:
		return nil
	}
	for _, row := range rows {
		if row.State == Finished && !tracked[row.ParentKey()] {
			order = append(order, row)
		}
	}
	return order
}
