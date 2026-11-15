"""Focused socket-ownership checks for the disposable compatibility fixture."""

import contextlib
import importlib.util
import io
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest
from unittest import mock


spec = importlib.util.spec_from_file_location(
    "mailpit_matrix", pathlib.Path(__file__).with_name("verify-mailpit-matrix.py")
)
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)

SERVER = r'''
import json, select, socket, sys

listener = socket.socket()
listener.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
listener.bind(("127.0.0.1", int(sys.argv[1])))
listener.listen()
print(listener.getsockname()[1], flush=True)
ready, _, _ = select.select([listener, sys.stdin], [], [], 10)
if sys.stdin in ready:
    sys.stdin.readline()
    listener.close()
    print("released", flush=True)
    sys.stdin.read()
elif listener in ready:
    conn, _ = listener.accept()
    with conn:
        conn.settimeout(10)
        greeting = bytes.fromhex(sys.argv[2])
        if greeting:
            conn.sendall(greeting)
        try:
            data = conn.recv(65536)
        except ConnectionResetError:
            data = b""
        if data:
            while b"\r\n\r\n" not in data:
                data += conn.recv(65536)
            head, body = data.split(b"\r\n\r\n", 1)
            length = next((int(line.split(b":", 1)[1]) for line in head.split(b"\r\n")
                           if line.lower().startswith(b"content-length:")), 0)
            while len(body) < length:
                body += conn.recv(65536)
            data = head + b"\r\n\r\n" + body
            conn.sendall(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nOK")
        print(json.dumps({"received": data.decode("ascii")}), flush=True)
'''


class Listener:
    def __init__(self, port=0, greeting=b""):
        self.process = subprocess.Popen(
            [sys.executable, "-u", "-c", SERVER, str(port), greeting.hex()],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True,
        )
        self.port = int(self.process.stdout.readline())

    def release(self):
        self.process.stdin.write("release\n")
        self.process.stdin.flush()
        if self.process.stdout.readline().strip() != "released":
            raise AssertionError("listener did not release its port")

    def received(self):
        return json.loads(self.process.stdout.readline())["received"]

    def stop(self):
        if self.process.poll() is None:
            self.process.terminate()
        self.process.communicate(timeout=5)


class ConnectionOwnershipTests(unittest.TestCase):
    def listener(self, port=0, greeting=b""):
        listener = Listener(port, greeting)
        self.addCleanup(listener.stop)
        return listener

    def test_owned_connection_can_send_delete(self):
        listener = self.listener()
        code, body = matrix.response(listener.process, listener.port, "/api/v1/messages", "DELETE", b"{}")
        self.assertEqual((code, body), (200, b"OK"))
        self.assertTrue(listener.received().startswith("DELETE /api/v1/messages HTTP/1.1\r\n"))

    def test_replacement_listener_receives_no_bytes(self):
        original = self.listener()
        listening = subprocess.run(
            ["lsof", "-nP", "-a", "-p", str(original.process.pid), "-iTCP", "-sTCP:LISTEN", "-Fn"],
            capture_output=True, text=True, check=True,
        )
        self.assertIn(f"n127.0.0.1:{original.port}\n", listening.stdout)
        original.release()
        replacement = self.listener(original.port)
        self.assertIsNone(original.process.poll())
        with self.assertRaises(RuntimeError):
            matrix.response(original.process, original.port, "/api/v1/messages", "DELETE", b"{}")
        self.assertEqual(replacement.received(), "")

    def test_inspection_failure_receives_no_bytes(self):
        listener = self.listener()
        with mock.patch.object(matrix.subprocess, "run", side_effect=OSError("inspection unavailable")):
            with self.assertRaises(RuntimeError):
                matrix.response(listener.process, listener.port, "/api/v1/messages", "DELETE", b"{}")
        self.assertEqual(listener.received(), "")

    def test_closed_verified_connection_is_not_reopened(self):
        listener = self.listener()
        verify = matrix.verify_connected_peer

        def verify_then_close(process, connection):
            verify(process, connection)
            connection.close()

        with mock.patch.object(matrix, "verify_connected_peer", side_effect=verify_then_close):
            with self.assertRaises(OSError):
                matrix.response(listener.process, listener.port, "/api/v1/messages", "DELETE", b"{}")
        self.assertEqual(listener.received(), "")

    def test_wrong_owner_greeting_is_not_parsed_or_sent_commands(self):
        owner = self.listener()
        for protocol, greeting in (("SMTP", b"554 untrusted-replacement\r\n"),
                                   ("POP3", b"-ERR untrusted-replacement\r\n")):
            with self.subTest(protocol=protocol):
                replacement = self.listener(greeting=greeting)
                client = getattr(matrix, f"Fixture{protocol}")
                with self.assertRaisesRegex(RuntimeError, "fixture process does not own") as raised:
                    client(owner.process, replacement.port)
                self.assertNotIn("untrusted-replacement", str(raised.exception))
                self.assertEqual(replacement.received(), "")


class FixtureResultTests(unittest.TestCase):
    def test_identical_cleanup_errors_fail_after_complete_observations(self):
        @contextlib.contextmanager
        def broken_cleanup(_binary, kind, _directory):
            yield 1, 2, 3, kind
            raise RuntimeError("synthetic cleanup failure")

        def complete_inspection(_http, _smtp, _pop, kind, observations):
            observations.update(matrix.expected_observations())
            observations["unknown_delete_field"] = (
                {"status": 200, "remaining": 0} if kind == "mailpit"
                else {"status": 400, "remaining": 2}
            )

        with tempfile.TemporaryDirectory() as directory:
            paths = [pathlib.Path(directory) / name for name in ("mailpit", "devlab")]
            for path in paths:
                path.touch(mode=0o700)
            argv = ["fixture", "--mailpit", str(paths[0]), "--devlab", str(paths[1]),
                    "--devlab-revision", "a" * 40]
            output = io.StringIO()
            with mock.patch.object(sys, "argv", argv), \
                 mock.patch.object(matrix, "digest", return_value=matrix.REFERENCE_SHA256), \
                 mock.patch.object(matrix, "instance", side_effect=broken_cleanup), \
                 mock.patch.object(matrix, "inspect", side_effect=complete_inspection), \
                 contextlib.redirect_stdout(output):
                try:
                    matrix.main()
                except SystemExit as error:
                    exit_code = error.code
                else:
                    exit_code = 0

        result = json.loads(output.getvalue())
        self.assertEqual(result["observations"]["mailpit"]["fixture_error"],
                         "RuntimeError: synthetic cleanup failure")
        self.assertEqual(result["observations"]["devlab"]["fixture_error"],
                         result["observations"]["mailpit"]["fixture_error"])
        self.assertEqual(result["unexpected_differences"], [])
        self.assertEqual(result["expected_value_failures"], {"mailpit": [], "devlab": []})
        self.assertTrue(result["expected_strict_delete_difference"])
        self.assertEqual(exit_code, 1)


if __name__ == "__main__":
    unittest.main()
