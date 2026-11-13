#!/usr/bin/env python3
"""Alternating oversized and valid responses for a disposable local AI test."""
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Provider(BaseHTTPRequestHandler):
    def log_message(self, *_args):
        pass

    def do_POST(self):
        try:
            length = int(self.headers.get('Content-Length', '0'))
            if self.path != '/v1/chat/completions' or length < 1 or length > 32768:
                raise ValueError('unexpected request')
            payload = json.loads(self.rfile.read(length))
            if payload.get('model') != 'synthetic-model' or 'synthetic AI output test' not in json.dumps(payload):
                raise ValueError('unexpected synthetic input')
        except (ValueError, json.JSONDecodeError):
            self.send_error(400)
            return
        with self.server.lock:
            self.server.requests += 1
            oversized = self.server.requests % 2 == 1
        content = 'synthetic-oversized-output-' + 'x' * 32768 if oversized else 'Synthetic retry result'
        body = json.dumps({'choices': [{'finish_reason': 'stop', 'message': {'content': content}}]}).encode()
        self.send_response(200)
        self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(body)))
        self.end_headers()
        self.wfile.write(body)


server = ThreadingHTTPServer(('127.0.0.1', 19051), Provider)
server.lock = threading.Lock()
server.requests = 0
server.serve_forever()
