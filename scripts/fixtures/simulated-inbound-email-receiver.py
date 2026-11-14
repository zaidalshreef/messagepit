#!/usr/bin/env python3
"""Synthetic incoming-email receiver for the disposable browser fixture."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import ssl
import threading

if os.environ.get("DEVLAB_SYNTHETIC_INBOUND_EMAIL_FIXTURE") != "1":
    raise SystemExit("This receiver requires a disposable synthetic workspace")

events = []
lock = threading.Lock()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        if self.path == "/fixture":
            payload = b'{"fixture":"mim-devlab-inbound-email-test"}'
        elif self.path == "/events":
            with lock:
                payload = json.dumps(events).encode()
        else:
            self.send_error(404)
            return
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        if self.path == "/configure":
            environment = json.loads(body)["environment"]
            targets = [{"environment_id": environment, "url": url, "allowed_ips": ["127.0.0.1/32"]}
                       for url in ("http://127.0.0.1:19086/incoming", "https://127.0.0.1:19087/incoming")]
            with open("/state/incoming-email-policy.next", "w", encoding="utf-8") as file:
                json.dump({"targets": targets}, file)
            os.replace("/state/incoming-email-policy.next", "/state/incoming-email-policy.json")
            self.send_response(204)
            self.end_headers()
            return
        if self.path != "/incoming":
            self.send_error(404)
            return
        try:
            payload = json.loads(body)
        except (UnicodeDecodeError, json.JSONDecodeError):
            self.send_error(400)
            return
        with lock:
            events.append({"protocol": "https" if isinstance(self.connection, ssl.SSLSocket) else "http",
                           "payload": payload,
                           "simulated": self.headers.get("X-MIM-DevLab-Simulation") == "true"})
        self.send_response(200)
        self.end_headers()


secure = ThreadingHTTPServer(("127.0.0.1", 19087), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/state/receiver.crt", "/state/receiver.key")
secure.socket = context.wrap_socket(secure.socket, server_side=True)
threading.Thread(target=secure.serve_forever, daemon=True).start()
ThreadingHTTPServer(("0.0.0.0", 19086), Handler).serve_forever()
