// agent-key adapter for OpenCode 1.x.
import { spawn } from "node:child_process"

const executable = __EXECUTABLE__
const environment = __ENVIRONMENT__

export const AgentKey = async ({ directory }) => {
  // OpenCode dispatches callbacks without awaiting them. Preserve ask/reply order.
  let tail = Promise.resolve()
  return {
    event({ event }) {
      const p = event.properties
      if (!p) return
      let kind, request_id
      switch (event.type) {
        case "permission.asked": kind = "ask"; request_id = p.id; break
        case "permission.replied": kind = "reply"; request_id = p.requestID; break
        case "session.idle":
        case "session.deleted": kind = "finish"; break
        default: return
      }
      const session_id = p.sessionID || p.info?.id
      if (!session_id || (kind !== "finish" && !request_id)) return
      const payload = JSON.stringify({ session_id, request_id, kind, cwd: directory })
      tail = tail.then(() => new Promise(resolve => {
        const child = spawn(executable, ["event", "opencode", environment], {
          stdio: ["pipe", "ignore", "ignore"], windowsHide: true, timeout: 1800,
        })
        child.once("error", resolve)
        child.once("close", resolve)
        child.stdin.on("error", () => {})
        child.stdin.end(payload)
      })).catch(() => {})
    },
  }
}
