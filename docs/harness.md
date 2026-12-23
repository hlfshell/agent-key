# Connect another agent harness

Publish one JSON event on stdin to the installed `agentkey.exe`. Use a stable lowercase harness name, environment and session ID. For example, in Windows PowerShell:

```powershell
'{"session_id":"job-7","kind":"connect","title":"Review build"}' |
    & "$env:LOCALAPPDATA\AgentKey\agentkey.exe" event my-harness Windows
```

| Event kind | When to send it |
|---|---|
| `connect` | A session opens |
| `resume` | The session starts work |
| `ask` | A permission request or question needs a human |
| `reply` | That request was answered or canceled |
| `finish` | The session finishes and is ready for another instruction |
| `update` | Session metadata changes |
| `disconnect` | The session closes |

Use the same `request_id` for an `ask` and its corresponding `reply`. Optional fields include `title`, `cwd` and a short `tool` label. Use `"tool":"Question"` to classify a question separately from a permission request. Keep prompts, arguments and secrets out of the payload. The helper expires sessions that stop reporting without disconnecting after four hours.

From WSL, invoke the Windows executable through its `wslpath`-translated path and use an environment such as `WSL/Ubuntu-24.04`. Use **Choose window** in the agent-key dashboard to link the terminal.


To group a subagent, give it its own `session_id` and include its parent's ID in `parent_session_id`. Both sessions must belong to the same agent and environment. A child whose parent is unavailable appears as a standalone session. Claude Code subagent lifecycle hooks and OpenCode session metadata can supply the relationship automatically.
