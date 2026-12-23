package attention

import (
	"path"
	"slices"
	"strings"
	"time"
)

const lifetime = 4 * time.Hour

type session struct{ agent, env, id string }
type key struct {
	session
	request string
}

func (a Event) Project() string {
	p := strings.TrimRight(strings.ReplaceAll(a.Cwd, "\\", "/"), "/")
	if p == "" {
		return a.Cwd
	}
	return path.Base(p)
}

type Queue struct {
	alerts    []Event // in arrival order
	closed    map[key]time.Time
	activity  map[session]time.Time
	prepared  map[session]Event
	ended     map[session]time.Time
	sessions  map[session]Session
	dismissed map[session]time.Time
}

func identity(e Event) key {
	return key{session{e.Agent, e.Env, e.Session}, e.Request}
}

func (q *Queue) Apply(e Event, now time.Time) {
	if !e.Valid() || e.At.Before(now.Add(-lifetime)) || e.At.After(now.Add(time.Minute)) {
		return
	}
	if q.closed == nil {
		q.closed = make(map[key]time.Time)
		q.activity = make(map[session]time.Time)
		q.prepared = make(map[session]Event)
		q.ended = make(map[session]time.Time)
	}
	k := identity(e)
	if ignoredAt, dismissed := q.dismissed[k.session]; dismissed {
		if e.Kind == "disconnect" && e.At.After(ignoredAt) {
			delete(q.dismissed, k.session)
		} else if e.At.After(ignoredAt) {
			q.dismissed[k.session] = e.At
		}
		return
	}
	if e.Kind != "ask" && e.Kind != "fallback" {
		q.track(k.session, e)
	}
	switch e.Kind {
	case "prepare":
		if e.At.After(q.prepared[k.session].At) && e.At.After(q.activity[k.session]) {
			q.prepared[k.session] = e
		}
	case "ask", "fallback":
		if prior := q.prepared[k.session]; e.Agent == "claude" && !prior.At.After(e.At) && prior.At.After(q.activity[k.session]) && e.Request == "" && (e.Tool == prior.Tool || e.Kind == "fallback") {
			e.Request = prior.Request
			e.Tool = prior.Tool
			k = identity(e)
		}
		if !e.At.After(q.ended[k.session]) {
			return
		}
		if _, seen := q.closed[k]; seen && e.Request != "" && (e.Agent != "codex" || !e.At.After(q.closed[k])) {
			return
		}
		if e.Agent == "claude" {
			last := q.activity[k.session]
			if !e.At.After(last) || (e.Kind == "fallback" && !last.IsZero() && !q.prepared[k.session].At.After(last)) {
				return
			}
		}
		for i, a := range q.alerts {
			old := identity(a)
			if old.session != k.session {
				continue
			}
			if old == k || (e.Agent == "claude" && (e.Kind == "fallback" || a.Kind == "fallback")) {
				if a.Console == nil && e.Console != nil {
					q.alerts[i].Console = e.Console
					q.track(k.session, e)
				}
				if a.Kind == "fallback" && e.Kind == "ask" {
					if e.Console == nil {
						e.Console = a.Console
					}
					q.alerts[i] = e
					q.track(k.session, e)
				}
				return
			}
		}
		q.alerts = append(q.alerts, e)
		q.track(k.session, e)
	case "reply", "resume", "finish", "disconnect":
		if e.Kind == "resume" && e.Agent != "claude" && e.Agent != "codex" {
			return
		}
		if e.Agent == "claude" && e.At.After(q.activity[k.session]) {
			q.activity[k.session] = e.At
		}
		if e.Kind == "reply" && e.Request != "" {
			q.closed[k] = e.At
		}
		if e.Kind != "reply" && e.At.After(q.ended[k.session]) {
			q.ended[k.session] = e.At
		}
		q.alerts = slices.DeleteFunc(q.alerts, func(a Event) bool {
			old := identity(a)
			if old.session != k.session || a.At.After(e.At) {
				return false
			}
			if e.Kind == "reply" && old.request != k.request {
				if e.Agent != "claude" || old.request != "" || (a.Tool != "" && e.Tool != "" && a.Tool != e.Tool) {
					return false
				}
			}
			if old.request != "" {
				q.closed[old] = e.At
			}
			return true
		})
	}
}

// Dismiss hides a session and its alerts until it disconnects or expires.
func (q *Queue) Dismiss(key [3]string, now time.Time) bool {
	id := session{key[0], key[1], key[2]}
	row, exists := q.sessions[id]
	if !exists {
		return false
	}
	if q.dismissed == nil {
		q.dismissed = make(map[session]time.Time)
	}
	q.dismissed[id] = maxTime(now, row.At)
	delete(q.sessions, id)
	delete(q.prepared, id)
	q.alerts = slices.DeleteFunc(q.alerts, func(e Event) bool { return identity(e).session == id })
	return true
}

func maxTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

func (q *Queue) Expire(now time.Time) {
	cutoff := now.Add(-lifetime)
	for id, at := range q.dismissed {
		if at.Before(cutoff) {
			delete(q.dismissed, id)
		}
	}
	for id, s := range q.sessions {
		if s.At.Before(cutoff) {
			delete(q.sessions, id)
		}
	}
	q.alerts = slices.DeleteFunc(q.alerts, func(a Event) bool { return a.At.Before(cutoff) })
	for k, p := range q.prepared {
		if p.At.Before(cutoff) {
			delete(q.prepared, k)
		}
	}
	for k, t := range q.closed {
		if t.Before(cutoff) {
			delete(q.closed, k)
		}
	}
	for k, t := range q.activity {
		if t.Before(cutoff) {
			delete(q.activity, k)
		}
	}
	for k, t := range q.ended {
		if t.Before(cutoff) {
			delete(q.ended, k)
		}
	}
}

func (q *Queue) Pending() int { return len(q.alerts) }
