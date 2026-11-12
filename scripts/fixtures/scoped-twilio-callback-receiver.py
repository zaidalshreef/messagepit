#!/usr/bin/env python3
"""Disposable synthetic receiver; run only in an isolated test container."""
import base64
import hashlib
import hmac
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import ssl
import threading
from urllib.parse import parse_qs

if os.environ.get("DEVLAB_SYNTHETIC_CALLBACK_FIXTURE") != "1":
    raise SystemExit("This receiver is for an isolated synthetic test container only.")

state = {"key": "", "events": []}
lock = threading.Lock()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_GET(self):
        # This sentinel prevents the browser fixture from targeting an unrelated receiver.
        if self.path == "/fixture":
            payload = b'{"fixture":"mim-devlab-scoped-callback-test"}'
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        if self.path != "/events":
            self.send_error(404)
            return
        with lock:
            payload = json.dumps(state["events"]).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        if self.path == "/configure":
            data = json.loads(body)
            targets = [{"environment_id": data["environment"], "url": url,
                        "allowed_ips": ["127.0.0.1/32"]}
                       for url in ("http://127.0.0.1:19080/status", "https://127.0.0.1:19081/status")]
            temp = "/state/policy.next"
            with open(temp, "w", encoding="utf-8") as file:
                json.dump({"targets": targets}, file)
            os.replace(temp, "/state/policy.json")
            with lock:
                state["key"] = data["key"]
                state["events"] = []
            self.send_response(204)
            self.end_headers()
            return
        if self.path != "/status":
            self.send_error(404)
            return
        params = parse_qs(body.decode(), keep_blank_values=True)
        scheme = "https" if isinstance(self.connection, ssl.SSLSocket) else "http"
        callback_url = f"{scheme}://127.0.0.1:{self.server.server_port}/status"
        material = callback_url + "".join(key + params[key][0] for key in sorted(params))
        with lock:
            expected = base64.b64encode(hmac.new(state["key"].encode(), material.encode(), hashlib.sha1).digest()).decode()
            signed = hmac.compare_digest(expected, self.headers.get("X-Twilio-Signature", ""))
            state["events"].append({"status": params.get("MessageStatus", [""])[0], "signed": signed, "protocol": scheme})
        self.send_response(204)
        self.end_headers()


secure = ThreadingHTTPServer(("127.0.0.1", 19081), Handler)
context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
context.load_cert_chain("/state/receiver.crt", "/state/receiver.key")
secure.socket = context.wrap_socket(secure.socket, server_side=True)
threading.Thread(target=secure.serve_forever, daemon=True).start()
ThreadingHTTPServer(("0.0.0.0", 19080), Handler).serve_forever()
