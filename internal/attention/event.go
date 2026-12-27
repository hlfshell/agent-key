// Package attention models only the metadata needed to identify a waiting session.
package attention

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// WindowRef identifies a window for the lifetime of its owning process.
type WindowRef struct {
	Handle  uint64
	PID     uint32
	Created uint64
}

type Event struct {
	Agent   string
	Env     string
	Session string
	Parent  string
	Cwd     string
	Title   string
	Kind    string
	Request string
	Tool    string
	At      time.Time
	Console *WindowRef `json:",omitempty"`
}

// Decode discards prompts, tool inputs, results and notification text at ingress.
func Decode(agent, env string, r io.Reader, now time.Time) (Event, error) {
	var fields struct {
		Session      string          `json:"session_id"`
		Parent       string          `json:"parent_session_id"`
		AgentID      string          `json:"agent_id"`
		AgentType    string          `json:"agent_type"`
		Cwd          string          `json:"cwd"`
		Title        string          `json:"title"`
		Hook         string          `json:"hook_event_name"`
		Mode         string          `json:"permission_mode"`
		Notification string          `json:"notification_type"`
		Tool         string          `json:"tool_name"`
		Label        string          `json:"tool"`
		Response     json.RawMessage `json:"tool_response"`
		ToolID       string          `json:"tool_use_id"`
		Turn         string          `json:"turn_id"`
		Kind         string          `json:"kind"`
		Request      string          `json:"request_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r, 8<<20)).Decode(&fields); err != nil {
		return Event{}, err
	}
	e := Event{Agent: agent, Env: env, Session: fields.Session, Parent: fields.Parent, Cwd: fields.Cwd, Title: fields.Title, At: now}
	switch agent {
	case "claude":
		e.Tool, e.Request = fields.Tool, fields.ToolID
		switch fields.Hook {
		case "SubagentStart", "SubagentStop":
			if fields.AgentID != "" && fields.Session != "" {
				e.Session, e.Parent, e.Title = fields.AgentID, fields.Session, fields.AgentType
				e.Kind = "resume"
				if fields.Hook == "SubagentStop" {
					e.Kind = "finish"
				}
			}
		case "SessionStart":
			e.Kind = "connect"
		case "PreToolUse":
			e.Kind = "prepare"
			if e.Tool == "AskUserQuestion" {
				e.Kind = "ask"
			}
		case "PermissionRequest":
			e.Kind = "ask"
		case "Notification":
			if fields.Notification == "permission_prompt" {
				e.Kind = "fallback"
			}
		case "PostToolUse", "PostToolUseFailure":
			e.Kind = "reply"
		case "UserPromptSubmit":
			e.Kind = "resume"
		case "Stop":
			e.Kind = "finish"
		case "SessionEnd":
			e.Kind = "disconnect"
		}
	case "codex":
		e.Tool = fields.Tool
		switch fields.Hook {
		case "SessionStart":
			e.Kind = "connect"
		case "UserPromptSubmit":
			e.Kind = "resume"
		case "PermissionRequest", "PreToolUse", "PostToolUse":
			if fields.Turn != "" && fields.Tool != "" && (fields.Hook != "PreToolUse" || e.IsQuestion()) {
				e.Kind = "ask"
				if fields.Tool == "request_user_input_async" {
					// Returning from this tool means the question was posted.
					// Only user input or turn termination clears it.
					if fields.Hook != "PostToolUse" || !acceptedQuestion(fields.Response) {
						break
					}
				} else if fields.Hook == "PostToolUse" {
					e.Kind = "reply"
				}
				if fields.Hook == "PermissionRequest" && !e.IsQuestion() && (fields.Mode == "dontAsk" || fields.Mode == "bypassPermissions") {
					e.Kind = "update"
				}
				// PermissionRequest does not expose a tool-use ID.
				e.Request = fields.Turn + "/" + fields.Tool
				if e.IsQuestion() && fields.ToolID != "" {
					e.Request += "/" + fields.ToolID
				}
			}
		case "Stop", "Interrupt":
			e.Kind = "finish"
		case "SessionEnd":
			e.Kind = "disconnect"
		}
	default:
		e.Kind, e.Request, e.Tool = fields.Kind, fields.Request, fields.Tool
		if fields.Label != "" {
			e.Tool = fields.Label
		}
	}
	if !e.Valid() {
		return Event{}, errors.New("unsupported or incomplete event")
	}
	return e, nil
}

// Codex can send the result as an object or as JSON inside a string.
func acceptedQuestion(raw json.RawMessage) bool {
	if len(raw) > 0 && raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return false
		}
		raw = json.RawMessage(text)
	}
	var result struct {
		Accepted bool `json:"accepted"`
	}
	return json.Unmarshal(raw, &result) == nil && result.Accepted
}

func (e Event) Valid() bool {
	if !validAgent(e.Agent) {
		return false
	}
	if e.Session == "" || e.Env == "" || e.At.IsZero() || len(e.Env) > 512 || len(e.Session) > 1024 || len(e.Parent) > 1024 || e.Parent == e.Session || len(e.Request) > 1024 || len(e.Tool) > 512 || len(e.Cwd) > 32768 || len(e.Title) > 1024 {
		return false
	}
	if strings.ContainsAny(e.Session+e.Parent+e.Env+e.Request+e.Cwd+e.Tool+e.Title, "\x00\r\n") {
		return false
	}
	switch e.Kind {
	case "ask", "reply":
		return e.Agent == "claude" || e.Request != ""
	case "prepare", "fallback":
		return e.Agent == "claude"
	case "connect", "update", "resume", "finish", "disconnect":
		return true
	}
	return false
}

func validAgent(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
