"""A loopback Anthropic Messages fixture. The agents own permission decisions."""
import json
import threading
import uuid
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

COMMAND = "printf x >> agent-key-proof"


class Messages(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def do_POST(self):
        if self.path.split("?")[0] != "/v1/messages":
            self.send_error(404)
            return
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        names = {tool.get("name") for tool in request.get("tools", [])}
        tool = next((name for name in ("Bash", "bash") if name in names), None)
        with self.server.lock:
            use_tool = tool and self.server.armed
            if use_tool:
                self.server.armed = False
        if use_tool:
            block = {"type": "tool_use", "id": "toolu_" + uuid.uuid4().hex,
                     "name": tool, "input": {"command": COMMAND, "description": "Mark the approved test action"}}
            initial = dict(block, input={})
            delta = {"type": "input_json_delta", "partial_json": json.dumps(block["input"])}
        else:
            block = {"type": "text", "text": "Test complete."}
            initial = dict(block, text="")
            delta = {"type": "text_delta", "text": block["text"]}
        message = {"type": "message", "id": "msg_" + uuid.uuid4().hex, "role": "assistant",
                   "model": request["model"], "content": [block], "stop_sequence": None,
                   "stop_reason": "tool_use" if use_tool else "end_turn",
                   "usage": {"input_tokens": 12, "output_tokens": 10}}
        self.send_response(200)
        if request.get("stream"):
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            self.event("message_start", message=dict(message, content=[], stop_reason=None))
            self.event("content_block_start", index=0, content_block=initial)
            self.event("content_block_delta", index=0, delta=delta)
            self.event("content_block_stop", index=0)
            self.event("message_delta", delta={"stop_reason": message["stop_reason"], "stop_sequence": None},
                       usage={"output_tokens": 10})
            self.event("message_stop")
        else:
            data = json.dumps(message).encode()
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

    def event(self, name, **fields):
        data = json.dumps(dict(type=name, **fields))
        self.wfile.write(f"event: {name}\ndata: {data}\n\n".encode())
        self.wfile.flush()


@contextmanager
def local_model():
    with ThreadingHTTPServer(("127.0.0.1", 0), Messages) as server:
        server.armed = False
        server.lock = threading.Lock()
        worker = threading.Thread(target=server.serve_forever, daemon=True)
        worker.start()
        try:
            yield server
        finally:
            server.shutdown()
            worker.join()
