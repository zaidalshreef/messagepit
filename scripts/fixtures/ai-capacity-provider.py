#!/usr/bin/env python3
"""Synthetic, controllable model service for an isolated AI capacity browser test."""
import argparse
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Provider(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def respond(self, status, value):
        body = json.dumps(value).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        try:
            self.wfile.write(body)
        except (BrokenPipeError, ConnectionResetError):
            pass

    def do_GET(self):
        if self.path != "/__fixture/state":
            self.respond(404, {})
            return
        with self.server.lock:
            started = self.server.started
        self.respond(200, {"fixture": "synthetic-ai-capacity", "started": started})

    def do_POST(self):
        if self.path == "/__fixture/release":
            self.server.release.set()
            self.respond(200, {"released": True})
            return
        if self.path != "/v1/chat/completions":
            self.respond(404, {})
            return
        try:
            length = int(self.headers.get("Content-Length", "0"))
            if length < 1 or length > 32768:
                raise ValueError("invalid request size")
            payload = json.loads(self.rfile.read(length))
            if payload.get("model") != "synthetic-model" or "synthetic capacity payload" not in json.dumps(payload):
                raise ValueError("unexpected synthetic input")
        except (ValueError, json.JSONDecodeError):
            self.respond(400, {"error": "invalid synthetic request"})
            return
        with self.server.lock:
            self.server.started += 1
        if not self.server.release.wait(25):
            self.respond(503, {"error": "fixture timed out"})
            return
        self.respond(200, {"choices": [{"finish_reason": "stop", "message": {"content": "Synthetic AI result"}}]})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--host", default="127.0.0.1")
    parser.add_argument("--port", type=int, default=19050)
    args = parser.parse_args()
    server = ThreadingHTTPServer((args.host, args.port), Provider)
    server.daemon_threads = True
    server.lock = threading.Lock()
    server.release = threading.Event()
    server.started = 0
    server.serve_forever()


if __name__ == "__main__":
    main()
