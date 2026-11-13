#!/usr/bin/env python3
"""Local-only synthetic analysis service for the disposable browser test."""
import email
import json
import socketserver
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

lock = threading.Lock()
reports = []


class Analyzer(socketserver.BaseRequestHandler):
    def handle(self):
        data = bytearray()
        while True:
            chunk = self.request.recv(65536)
            if not chunk:
                break
            data.extend(chunk)
            if len(data) > 1_000_000:
                return
        header, separator, body = bytes(data).partition(b"\r\n\r\n")
        if header.startswith(b"REPORT ") and separator:
            message = email.message_from_bytes(body)
            attachment = any(part.get_payload(decode=True) == b"synthetic-attachment" for part in message.walk() if not part.is_multipart())
            with lock:
                reports.append({"synthetic_subject": message.get("Subject") == "Synthetic service analysis", "synthetic_attachment": attachment})
            self.request.sendall(b"SPAMD/1.5 0 EX_OK\r\nSpam: False ; 2.0 / 5.0\r\n\r\n")
        else:
            self.request.sendall(b"SPAMD/1.5 0 PONG\r\n\r\n")


class Status(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/stats":
            self.send_error(404)
            return
        with lock:
            body = json.dumps({"reports": reports}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


class AnalysisServer(socketserver.ThreadingTCPServer):
    allow_reuse_address = True
    daemon_threads = True


with AnalysisServer(("0.0.0.0", 783), Analyzer) as server:
    threading.Thread(target=server.serve_forever, daemon=True).start()
    ThreadingHTTPServer(("0.0.0.0", 8080), Status).serve_forever()
