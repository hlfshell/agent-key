// agent-key adapter for OpenCode 1.x.
import { spawn } from "node:child_process"

const executable = __EXECUTABLE__
const environment = __ENVIRONMENT__

export const AgentKey = async ({ directory }) => {
  // OpenCode dispatches callbacks without awaiting them. Preserve ask/reply order.
  let tail = Promise.resolve()
  const sessions = new Set()
  function forward(fields) {
    const payload = JSON.stringify(fields)
    tail = tail.then(() => new Promise(resolve => {
      const child = spawn(executable, ["event", "opencode", environment], {
        stdio: ["pipe", "ignore", "ignore"], windowsHide: true, timeout: 1800,
      })
      child.once("error", resolve)
      child.once("close", resolve)
      child.stdin.on("error", () => {})
      child.stdin.end(payload)
    })).catch(() => {})
  }
  return {
    event({ event }) {
      const p = event.properties
      if (!p) return
      let kind, request_id, tool
      switch (event.type) {
        case "server.instance.disposed":
          for (const session_id of sessions) forward({session_id, kind: "disconnect", cwd: directory})
          sessions.clear()
          return
        case "permission.asked": kind = "ask"; request_id = p.id; break
        case "permission.replied": kind = "reply"; request_id = p.requestID; break
        case "question.asked": kind = "ask"; request_id = p.id; tool = "Question"; break
        case "question.replied":
        case "question.rejected": kind = "reply"; request_id = p.requestID; break
        case "session.created": kind = "connect"; break
        case "session.updated": kind = "update"; break
        case "session.status":
          if (p.status?.type === "idle") return
          kind = "resume"; break
        case "session.idle": kind = "finish"; break
        case "session.deleted": kind = "disconnect"; break
        default: return
      }
      const session_id = p.sessionID || p.info?.id
      if (!session_id || ((kind === "ask" || kind === "reply") && !request_id)) return
      const title = typeof p.info?.title === "string" ? p.info.title.replace(/[\r\n\0]/g, " ").slice(0, 240) : undefined
      if (kind === "disconnect") sessions.delete(session_id)
      else sessions.add(session_id)
      forward({ session_id, request_id, kind, tool, title, parent_session_id: p.info?.parentID, cwd: p.info?.directory || directory })
    },
  }
}
