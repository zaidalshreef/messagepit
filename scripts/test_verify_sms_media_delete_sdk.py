#!/usr/bin/env python3
"""Check the media SDK fixture does not send requests to unowned listeners."""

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

script = pathlib.Path(__file__).with_name("verify-sms-media-delete-sdk.py")
spec = importlib.util.spec_from_file_location("media_delete_fixture", script)
media = importlib.util.module_from_spec(spec)
spec.loader.exec_module(media)


class MediaFixtureSafetyTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="media-sdk-safety-")
        media.fixture.GatewayHandler = media.Gateway
        self.state = media.fixture.State("standalone", pathlib.Path(self.directory.name))
        self.state.start()

    def tearDown(self):
        self.state.close()
        self.directory.cleanup()

    def request(self, method, path, body="", authenticated=True):
        connection = http.client.HTTPConnection("127.0.0.1", self.state.gateway.server_port, timeout=8)
        headers = {"X-DevLab-Fixture": self.state.gateway_token} if authenticated else {}
        try:
            connection.request(method, path, body=body, headers=headers)
            response = connection.getresponse()
            response.read()
            return response.status
        finally:
            connection.close()

    def test_rejects_unowned_or_unexpected_requests(self):
        collection = media.COLLECTION
        item = collection[:-5] + "/SM" + "0" * 32 + "/Media.json"
        self.assertEqual(self.request("POST", collection, authenticated=False), 403)
        self.assertEqual(self.request("DELETE", collection), 404)
        self.assertEqual(self.request("DELETE", item), 400)
        body = urllib.parse.urlencode({"From": "+15550001111", "To": "+15552223333", "Body": "x" * 300,
                                       "MediaUrl": "https://unexpected.example/file"})
        self.assertEqual(self.request("POST", collection, body), 400)
        self.assertEqual(self.request("GET", "/outside-the-fixture"), 404)

    def test_unowned_socket_receives_no_http_bytes(self):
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
            path = media.COLLECTION[:-5] + "/SM" + "0" * 32 + ".json"
            self.assertEqual(self.request("GET", path), 502)
            thread.join(timeout=7)
            self.assertEqual(observed, [b""])
        finally:
            listener.close()
            process.terminate()
            process.wait(timeout=5)
            thread.join(timeout=7)


if __name__ == "__main__":
    unittest.main()
