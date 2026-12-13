"""Drive a real CLI permission lifecycle and observe the Agent Key helper."""
import argparse
from contextlib import ExitStack
import json
import os
from pathlib import Path
import queue
import signal
import socket
import subprocess
import tempfile
import threading
import time
from urllib.error import URLError
from urllib.request import Request, urlopen

from model import COMMAND, local_model

BRIDGE = Path(__file__).parent / "test tools" / "agentkey"


def wait_for(description, probe, seconds=15):
    end = time.monotonic() + seconds
    while time.monotonic() < end:
        if value := probe():
            return value
        time.sleep(0.05)
    raise AssertionError(f"Timed out waiting for {description}")


def start(stack, args, env, cwd, **kwargs):
    proc = subprocess.Popen(args, env=env, cwd=cwd, start_new_session=True, **kwargs)

    def cleanup():
        try:
            os.killpg(proc.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        proc.wait(timeout=5)

    stack.callback(cleanup)
    return proc


class Helper:
    def __init__(self, stack, agent, env, config_file, project):
        self.agent = agent
        self.project = project
        self.socket = env["AGENT_KEY_TEST_SOCKET"]
        start(stack, [BRIDGE, "serve", agent, config_file], env, project)
        wait_for("helper startup", lambda: Path(self.socket).is_socket())
        assert self.state()["LED"] == "disconnected"

    def state(self, cmd="status"):
        with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
            client.settimeout(2)
            client.connect(self.socket)
            client.sendall(json.dumps({"Command": cmd}).encode() + b"\n")
            with client.makefile("rb") as response:
                return json.load(response)

    def history(self):
        return self.state()["History"] or []

    def waiting(self, session, request=None):
        wait_for("permission hook and amber LED", lambda: self.state()["LED"] == "attention")
        state = self.state("select")
        assert state["Pending"] == 1, state
        selected = state["Selected"]
        assert selected and selected["Agent"] == self.agent, state
        assert selected["Env"] == "Docker/" + self.agent, state
        assert selected["Cwd"] == str(self.project) and selected["Session"] == session, state
        if request:
            assert selected["Request"] == request, state
        assert not (self.project / "agent-key-proof").exists(), "tool executed before permission"

    def finished(self, since, session, expect_ask, expect_reply):
        wait_for("agent finish hook", lambda: any(
            t["Kind"] == "finish" and t["Session"] == session for t in self.history()[since:]))
        state = self.state()
        trace = state["History"][since:]
        assert state["Pending"] == 0 and state["LED"] in ("finished", "idle", "disconnected"), state
        assert all(t["Session"] == session and t["Pending"] <= 1 for t in trace), trace
        assert [t["Kind"] for t in trace].count("ask") == int(expect_ask), trace
        if expect_ask:
            ask = next(t for t in trace if t["Kind"] == "ask")
            assert ask["Pending"] == 1 and ask["LED"] == "attention", trace
        if expect_reply:
            assert any(t["Kind"] == "reply" and t["Pending"] == 0 for t in trace), trace
        if not expect_ask:
            assert all(t["Pending"] == 0 for t in trace), trace


def read_claude(stdout, rows):
    try:
        for line in stdout:
            rows.put(json.loads(line))
    finally:
        rows.put(None)


def test_claude(stack, env, project, model, helper):
    proc = start(stack, ["claude", "-p", "--verbose", "--input-format", "stream-json",
                         "--output-format", "stream-json", "--permission-prompt-tool", "stdio",
                         "--strict-mcp-config", "--setting-sources", "user", "--no-session-persistence",
                         "--model", "claude-sonnet-4-6", "--max-turns", "3"],
                 env, project, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    rows = queue.Queue()
    threading.Thread(target=read_claude, args=(proc.stdout, rows), daemon=True).start()

    def send(obj):
        proc.stdin.write(json.dumps(obj) + "\n")
        proc.stdin.flush()

    proof = project / "agent-key-proof"
    for choice in ("allow", "deny", "text only"):
        baseline = len(helper.history())
        model.armed = choice != "text only"
        send({"type": "user", "message": {"role": "user", "content": "Exercise the test action."},
              "parent_tool_use_id": None, "session_id": ""})
        prompts = 0
        session = None
        while True:
            row = rows.get(timeout=30)
            assert row, f"Claude exited before completing {choice}"
            if row.get("session_id"):
                session = row["session_id"]
            if row["type"] == "result":
                assert row.get("subtype") == "success" and not row.get("is_error"), row
                break
            if row["type"] != "control_request" or row["request"]["subtype"] != "can_use_tool":
                continue
            prompts += 1
            assert choice != "text only" and prompts == 1, row
            assert row["request"]["input"]["command"] == COMMAND
            helper.waiting(session, row["request"].get("tool_use_id"))
            if choice == "allow":
                wait_for("Claude delayed permission notification", lambda: any(
                    t["Kind"] == "fallback" for t in helper.history()[baseline:]))
                helper.waiting(session)
            decision = {"behavior": "allow", "updatedInput": row["request"]["input"]} if choice == "allow" else {
                "behavior": "deny", "message": "Test denial."}
            send({"type": "control_response", "response": {
                "subtype": "success", "request_id": row["request_id"], "response": decision}})
        assert prompts == int(choice != "text only")
        helper.finished(baseline, session, choice != "text only", choice == "allow")
        verify_action(proof, choice)
        print(f"PASS Claude Code: {choice}", flush=True)
    proc.stdin.close()
    assert proc.wait(timeout=10) == 0


def verify_action(proof, choice):
    if choice == "allow":
        assert proof.read_text() == "x", "approved command must execute exactly once"
        proof.unlink()
    else:
        assert not proof.exists(), "unexpected command execution"


def test_opencode(stack, env, project, model, helper):
    # Each container has its own loopback interface.
    base = "http://127.0.0.1:4096"
    start(stack, ["opencode", "serve", "--hostname", "127.0.0.1", "--port", "4096"],
          env, project, stdout=subprocess.DEVNULL)

    def api(path, body=None, timeout=20):
        req = Request(base + path, None if body is None else json.dumps(body).encode(),
                      {"Content-Type": "application/json", "x-opencode-directory": str(project)})
        with urlopen(req, timeout=timeout) as res:
            data = res.read()
            return json.loads(data) if data else None

    def ready():
        try:
            return api("/global/health", timeout=0.5)
        except (URLError, TimeoutError):
            return False

    wait_for("OpenCode server startup", ready)
    session = api("/session", {"title": "Agent Key integration test"})["id"]
    proof = project / "agent-key-proof"
    for choice in ("allow", "deny", "text only"):
        baseline = len(helper.history())
        model.armed = choice != "text only"
        api(f"/session/{session}/prompt_async", {"parts": [{"type": "text", "text": "Exercise the test action."}]})
        if choice != "text only":
            pending = wait_for("OpenCode permission request", lambda: api("/permission"))
            assert len(pending) == 1 and pending[0]["sessionID"] == session, pending
            request_id = pending[0]["id"]
            helper.waiting(session, request_id)
            # A held request remains selected and amber before the reply.
            time.sleep(0.3)
            helper.waiting(session, request_id)
            api(f"/permission/{request_id}/reply", {"reply": "once" if choice == "allow" else "reject"})
        helper.finished(baseline, session, choice != "text only", choice != "text only")
        if choice != "text only":
            events = helper.history()[baseline:]
            assert [t["Request"] for t in events if t["Kind"] == "reply"] == [request_id], events
        assert not api("/permission"), "agent still has a pending permission"
        verify_action(proof, choice)
        print(f"PASS OpenCode: {choice}", flush=True)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("agent", choices=["claude", "opencode"])
    agent = parser.parse_args().agent
    print(subprocess.check_output([agent, "--version"], text=True).strip(), flush=True)

    with ExitStack() as stack:
        root = Path(stack.enter_context(tempfile.TemporaryDirectory(prefix="agent-key-")))
        project = root / "sample project"
        project.mkdir()
        model = stack.enter_context(local_model())
        url = "http://127.0.0.1:" + str(model.server_port)
        env = dict(os.environ, AGENT_KEY_TEST_SOCKET=str(root / "helper.sock"),
                   XDG_CACHE_HOME=str(root / "cache"), XDG_STATE_HOME=str(root / "state"),
                   XDG_DATA_HOME=str(root / "data"), XDG_CONFIG_HOME=str(root / "config"))
        if agent == "claude":
            config = root / ".claude"
            config.mkdir()
            file = config / "settings.json"
            file.write_text(json.dumps({"permissions": {"ask": ["Bash"]}}))
            env.update(CLAUDE_CONFIG_DIR=str(config), ANTHROPIC_BASE_URL=url, ANTHROPIC_AUTH_TOKEN="fixture",
                       CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC="1", DISABLE_AUTOUPDATER="1")
        else:
            config = root / "config" / "opencode"
            config.mkdir(parents=True)
            # OpenCode loads the SDK from its global config at startup.
            for name in ("package.json", "package-lock.json", "node_modules"):
                (config / name).symlink_to(Path(__file__).parent / "opencode-deps" / name)
            (config / "opencode.json").write_text(json.dumps({
                "model": "local/test", "permission": {"bash": "ask"},
                "provider": {"local": {"npm": "@ai-sdk/anthropic", "name": "Test model",
                                       "options": {"baseURL": url + "/v1", "apiKey": "fixture"},
                                       "models": {"test": {"name": "Test model", "limit": {"context": 100000, "output": 1000}}}}}}))
            file = config / "plugins" / "agent-key.js"
            env.update(OPENCODE_CONFIG_DIR=str(config), OPENCODE_DISABLE_DEFAULT_PLUGINS="1",
                       OPENCODE_DISABLE_AUTOUPDATE="1", OPENCODE_DISABLE_MODELS_FETCH="1",
                       npm_config_offline="true", npm_config_fetch_retries="0")
        helper = Helper(stack, agent, env, file, project)
        try:
            (test_claude if agent == "claude" else test_opencode)(stack, env, project, model, helper)
        except Exception:
            print(f"Helper state on failure: {helper.state()}", flush=True)
            raise


if __name__ == "__main__":
    main()
