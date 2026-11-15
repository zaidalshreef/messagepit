#!/usr/bin/env python3
"""Check the disposable SMS SDK fixture's loopback and signature boundaries."""

import base64
import gzip
import hashlib
import hmac
import http.client
import importlib.util
import pathlib
import socket
import subprocess
import sys
import tempfile
import threading
import unittest
import urllib.parse


SCRIPT = pathlib.Path(__file__).with_name("verify-sms-queue-validity-sdk.py")
spec = importlib.util.spec_from_file_location("queue_sdk_fixture", SCRIPT)
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)


def post(port, path, body, headers=None):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=8)
    try:
        connection.request("POST", path, body=body, headers=headers or {})
        response = connection.getresponse()
        response.read()
        return response.status
    finally:
        connection.close()


class FixtureSafetyTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="queue-sdk-safety-")
        self.state = fixture.State("standalone", pathlib.Path(self.directory.name))
        self.state.start()

    def tearDown(self):
        self.state.close()
        self.directory.cleanup()

    def test_rejects_external_callback_before_connecting(self):
        headers = {"X-DevLab-Fixture": self.state.gateway_token}
        path = "/2010-04-01/Accounts/" + fixture.ACCOUNT + "/Messages.json"
        body = urllib.parse.urlencode({"StatusCallback": "https://invalid.example/status"})
        self.assertEqual(post(self.state.gateway.server_port, path, body, headers), 400)
        self.assertEqual(post(self.state.gateway.server_port, path, body), 403)

    def test_never_sends_http_bytes_to_unowned_listener(self):
        listener = socket.socket()
        listener.bind(("127.0.0.1", 0))
        listener.listen(1)
        listener.settimeout(6)
        self.state.sms_port = listener.getsockname()[1]
        process = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(30)"])
        self.state.process = process
        observed = []

        def receive():
            try:
                connection, _ = listener.accept()
                with connection:
                    connection.settimeout(6)
                    observed.append(connection.recv(4096))
            except OSError:
                pass

        thread = threading.Thread(target=receive)
        thread.start()
        try:
            headers = {"X-DevLab-Fixture": self.state.gateway_token}
            body = urllib.parse.urlencode({"StatusCallback": self.state.callback_url})
            path = "/2010-04-01/Accounts/" + fixture.ACCOUNT + "/Messages.json"
            self.assertEqual(post(self.state.gateway.server_port, path, body, headers), 502)
            thread.join(timeout=7)
            self.assertEqual(observed, [b""])
        finally:
            listener.close()
            process.terminate()
            process.wait(timeout=5)
            thread.join(timeout=7)

    def test_forwards_to_owned_listener_without_fixture_token(self):
        script = pathlib.Path(self.directory.name) / "owned.py"
        script.write_text(
            "import http.server,sys\n"
            "class H(http.server.BaseHTTPRequestHandler):\n"
            " def do_POST(self):\n"
            "  self.rfile.read(int(self.headers.get('Content-Length','0')))\n"
            "  self.send_response(500 if self.headers.get('X-DevLab-Fixture') else 201)\n"
            "  self.send_header('Content-Length','0'); self.end_headers()\n"
            " def log_message(self,*args): pass\n"
            "http.server.HTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()\n",
            encoding="utf-8",
        )
        port = fixture.matrix.reserve_ports(1)[0]
        process = subprocess.Popen([sys.executable, str(script), str(port)])
        self.state.process = process
        self.state.sms_port = port
        try:
            fixture.matrix.wait_for_owned_listeners(process, (port,))
            headers = {"X-DevLab-Fixture": self.state.gateway_token}
            body = urllib.parse.urlencode({"StatusCallback": self.state.callback_url})
            path = "/2010-04-01/Accounts/" + fixture.ACCOUNT + "/Messages.json"
            self.assertEqual(post(self.state.gateway.server_port, path, body, headers), 201)
        finally:
            process.terminate()
            process.wait(timeout=5)

    def test_receiver_checks_independent_callback_signature(self):
        params = {"MessageSid": "SMsynthetic", "MessageStatus": "failed", "ErrorCode": "30036"}
        material = self.state.callback_url + "".join(key + params[key] for key in sorted(params))
        signature = base64.b64encode(
            hmac.new(fixture.STANDALONE_SECRET.encode(), material.encode(), hashlib.sha1).digest()
        ).decode()
        body = urllib.parse.urlencode(params)
        headers = {"X-Twilio-Signature": signature}
        self.assertEqual(post(self.state.receiver.server_port, self.state.callback_path, body, headers), 204)
        self.assertEqual(post(self.state.receiver.server_port, self.state.callback_path, body), 204)
        with self.state.lock:
            self.assertEqual([event["signed"] for event in self.state.events], [True, False])

    def test_preserves_gzip_encoding_from_owned_listener(self):
        script = pathlib.Path(self.directory.name) / "gzip_owned.py"
        script.write_text(
            "import gzip,http.server,sys\n"
            "class H(http.server.BaseHTTPRequestHandler):\n"
            " def do_GET(self):\n"
            "  body=gzip.compress(b'{\\\"result\\\":\\\"ok\\\"}')\n"
            "  self.send_response(200); self.send_header('Content-Encoding','gzip')\n"
            "  self.send_header('Content-Type','application/json'); self.send_header('Content-Length',str(len(body)))\n"
            "  self.end_headers(); self.wfile.write(body)\n"
            " def log_message(self,*args): pass\n"
            "http.server.HTTPServer(('127.0.0.1',int(sys.argv[1])),H).serve_forever()\n",
            encoding="utf-8",
        )
        port = fixture.matrix.reserve_ports(1)[0]
        process = subprocess.Popen([sys.executable, str(script), str(port)])
        self.state.process, self.state.sms_port = process, port
        try:
            fixture.matrix.wait_for_owned_listeners(process, (port,))
            connection = http.client.HTTPConnection("127.0.0.1", self.state.gateway.server_port, timeout=8)
            try:
                path = "/2010-04-01/Accounts/" + fixture.ACCOUNT + "/Messages.json"
                connection.request("GET", path, headers={"X-DevLab-Fixture": self.state.gateway_token})
                response = connection.getresponse()
                body = response.read()
                self.assertEqual(response.status, 200)
                self.assertEqual(response.getheader("Content-Encoding"), "gzip")
                self.assertEqual(gzip.decompress(body), b'{"result":"ok"}')
            finally:
                connection.close()
        finally:
            process.terminate()
            process.wait(timeout=5)


if __name__ == "__main__":
    unittest.main()
