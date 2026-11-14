#!/usr/bin/env python3
"""Disposable receiver and policy fixture for scoped email browser tests."""
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import ssl
import threading

if os.environ.get("DEVLAB_SYNTHETIC_EMAIL_CALLBACK_FIXTURE") != "1":
    raise SystemExit("This receiver is for an isolated synthetic test container only.")

events = []
lock = threading.Lock()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        if self.path == "/fixture":
            payload = b'{"fixture":"mim-devlab-email-callback-test"}'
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
            data = json.loads(body)
            targets = [{"environment_id": data["environment"], "url": url, "allowed_ips": ["127.0.0.1/32"]}
                       for url in ("http://127.0.0.1:19082/status", "https://127.0.0.1:19083/status")]
            with open("/state/email-policy.next", "w", encoding="utf-8") as file:
                json.dump({"targets": targets}, file)
            os.replace("/state/email-policy.next", "/state/email-policy.json")
            with lock:
                events.clear()
            self.send_response(204)
            self.end_headers()
            return
        if self.path != "/status":
            self.send_error(404)
            return
        payload = json.loads(body)
        protocol = "https" if isinstance(self.connection, ssl.SSLSocket) else "http"
        with lock:
            events.append({"event": payload[0].get("event", ""), "recipient": payload[0].get("email", ""),
                           "protocol": protocol, "simulated": self.headers.get("X-MIM-DevLab-Simulation") == "true",
                           "signed": bool(self.headers.get("X-Twilio-Email-Event-Webhook-Signature"))})
        self.send_response(204)
        self.end_headers()


secure = ThreadingHTTPServer(("127.0.0.1", 19083), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/state/receiver.crt", "/state/receiver.key")
secure.socket = context.wrap_socket(secure.socket, server_side=True)
threading.Thread(target=secure.serve_forever, daemon=True).start()
ThreadingHTTPServer(("0.0.0.0", 19082), Handler).serve_forever()
