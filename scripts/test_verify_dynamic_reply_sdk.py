#!/usr/bin/env python3
"""Check that the reply SDK gateway only forwards to its owned listener."""

import http.client
import importlib.util
import pathlib
import socket
import subprocess
import sys
import threading
import unittest


script = pathlib.Path(__file__).with_name("verify-dynamic-reply-sdk.py")
spec = importlib.util.spec_from_file_location("dynamic_reply_sdk", script)
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)


class GatewaySafetyTest(unittest.TestCase):
    def setUp(self):
        self.state = fixture.State("open")
        self.state.start()

    def tearDown(self):
        self.state.close()

    def request(self, method, path, authenticated=True):
        connection = http.client.HTTPConnection("127.0.0.1", self.state.gateway.server_port, timeout=8)
        headers = {"X-DevLab-Fixture": self.state.gateway_token} if authenticated else {}
        try:
            connection.request(method, path, headers=headers)
            response = connection.getresponse()
            response.read()
            return response.status
        finally:
            connection.close()

    def test_rejects_unexpected_requests(self):
        self.assertEqual(self.request("POST", "/v3/mail/send", authenticated=False), 403)
        self.assertEqual(self.request("GET", "/v3/mail/send"), 404)
        self.assertEqual(self.request("GET", "/outside-the-fixture"), 404)
        self.assertEqual(self.request("GET", "/api/v1/environments/test/messages?unexpected=1"), 400)

    def test_unowned_socket_receives_no_http_bytes(self):
        listener = socket.socket()
        listener.bind(("127.0.0.1", 0))
        listener.listen(1)
        listener.settimeout(6)
        self.state.capture_port = listener.getsockname()[1]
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
            self.assertEqual(self.request("POST", "/v3/mail/send"), 502)
            thread.join(timeout=7)
            self.assertEqual(observed, [b""])
        finally:
            listener.close()
            process.terminate()
            process.wait(timeout=5)
            thread.join(timeout=7)


if __name__ == "__main__":
    unittest.main()
