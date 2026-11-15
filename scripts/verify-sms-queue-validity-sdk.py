#!/usr/bin/env python3
"""Run the pinned SMS SDK against owned, disposable native DevLab processes."""

import argparse
import base64
import hashlib
import hmac
import http.client
import http.server
import importlib.util
import json
import os
import pathlib
import re
import secrets
import signal
import subprocess
import sys
import tempfile
import threading
import urllib.parse


ROOT = pathlib.Path(__file__).resolve().parents[1]
ACCOUNT = "AC00000000000000000000000000000001"
STANDALONE_SECRET = "synthetic-queue-sdk-secret"
ADMIN_PASSWORD = "synthetic-queue-sdk-admin-password"
SMS_PATH = re.compile(
    rf"^/2010-04-01/Accounts/{ACCOUNT}/Messages(?:\.json|/(?:SM|MM)[0-9a-f]{{32}}\.json)$"
)
UI_PATH = re.compile(
    r"^/(?:auth/login|api/v1/groups|api/v1/groups/[A-Za-z0-9_-]+/projects|"
    r"api/v1/projects/[A-Za-z0-9_-]+/environments|"
    r"api/v1/environments/[A-Za-z0-9_-]+/(?:tokens|sms-queue-settings|"
    r"sms/(?:SM|MM)[0-9a-f]{32}/callback))$"
)

spec = importlib.util.spec_from_file_location("fixture_matrix", ROOT / "scripts/verify-mailpit-matrix.py")
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)


class LocalServer(http.server.ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = False


class QuietHandler(http.server.BaseHTTPRequestHandler):
    def setup(self):
        super().setup()
        self.connection.settimeout(8)

    def log_message(self, _format, *_args):
        pass

    def reply(self, status, body=b"", content_type="application/json", cookie=None, content_encoding=None):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Connection", "close")
        if cookie:
            self.send_header("Set-Cookie", cookie)
        if content_encoding:
            self.send_header("Content-Encoding", content_encoding)
        self.end_headers()
        if body:
            self.wfile.write(body)
        self.close_connection = True

    def read_body(self):
        if self.headers.get("Transfer-Encoding"):
            raise ValueError("chunked request rejected")
        size = int(self.headers.get("Content-Length", "0"))
        if size < 0 or size > 65536:
            raise ValueError("request body out of range")
        return self.rfile.read(size)


class CallbackHandler(QuietHandler):
    def do_POST(self):
        state = self.server.state
        if self.path != state.callback_path:
            return self.reply(404)
        try:
            data = self.read_body().decode("utf-8")
            pairs = urllib.parse.parse_qsl(data, keep_blank_values=True, strict_parsing=True)
            if len({key for key, _ in pairs}) != len(pairs):
                raise ValueError("duplicate callback field")
            params = dict(pairs)
            with state.lock:
                signing_key = state.signing_key
            material = state.callback_url + "".join(key + params[key] for key in sorted(params))
            expected = base64.b64encode(
                hmac.new(signing_key.encode(), material.encode(), hashlib.sha1).digest()
            ).decode()
            valid = bool(signing_key) and hmac.compare_digest(
                self.headers.get("X-Twilio-Signature", ""), expected
            )
            event = {
                "sid": params.get("MessageSid", ""),
                "status": params.get("MessageStatus", ""),
                "error_code": params.get("ErrorCode", ""),
                "signed": valid,
            }
            with state.lock:
                if len(state.events) >= 100:
                    return self.reply(429)
                state.events.append(event)
        except (UnicodeError, ValueError):
            return self.reply(400)
        self.reply(204)


class GatewayHandler(QuietHandler):
    def do_GET(self):
        self.handle_request()

    def do_POST(self):
        self.handle_request()

    def do_PUT(self):
        self.handle_request()

    def handle_request(self):
        state = self.server.state
        if not hmac.compare_digest(self.headers.get("X-DevLab-Fixture", ""), state.gateway_token):
            return self.reply(403)
        try:
            parsed = urllib.parse.urlsplit(self.path)
            if parsed.scheme or parsed.netloc or parsed.fragment:
                return self.reply(400)
            data = self.read_body()
            if parsed.path == "/__fixture/attest" and self.command == "GET":
                query = urllib.parse.parse_qs(parsed.query)
                challenge = query.get("challenge", [])
                if len(challenge) != 1 or not re.fullmatch(r"[0-9a-f]{32}", challenge[0]):
                    return self.reply(400)
                material = challenge[0] + "|" + state.callback_url + "|" + state.mode
                proof = hmac.new(state.gateway_token.encode(), material.encode(), hashlib.sha256).hexdigest()
                return self.reply(200, json.dumps({"proof": proof}).encode())
            if parsed.path == "/__fixture/events" and self.command == "GET":
                with state.lock:
                    events = list(state.events)
                return self.reply(200, json.dumps(events).encode())
            if parsed.path == "/__fixture/configure" and self.command == "POST" and state.mode == "local":
                payload = json.loads(data)
                environment, key = payload.get("environment"), payload.get("key")
                if not isinstance(environment, str) or not re.fullmatch(r"[A-Za-z0-9_-]{1,128}", environment):
                    return self.reply(400)
                if not isinstance(key, str) or not 10 <= len(key) <= 512:
                    return self.reply(400)
                policy = {"targets": [{
                    "environment_id": environment, "url": state.callback_url, "allowed_ips": ["127.0.0.1/32"]
                }]}
                pending = state.policy_path.with_suffix(".pending")
                pending.write_text(json.dumps(policy), encoding="utf-8")
                os.replace(pending, state.policy_path)
                with state.lock:
                    state.signing_key = key
                return self.reply(204)
            if SMS_PATH.fullmatch(parsed.path):
                if self.command not in ("GET", "POST"):
                    return self.reply(405)
                if self.command == "POST":
                    form = urllib.parse.parse_qs(data.decode("utf-8"), keep_blank_values=True)
                    allowed = {"From", "To", "Body", "StatusCallback", "ValidityPeriod"}
                    if set(form) - allowed or form.get("StatusCallback") != [state.callback_url]:
                        return self.reply(400)
                backend = state.sms_port
            elif state.mode == "local" and UI_PATH.fullmatch(parsed.path):
                backend = state.ui_port
            else:
                return self.reply(404)
            self.forward(state, backend, data)
        except (OSError, RuntimeError, ValueError, UnicodeError, json.JSONDecodeError, http.client.HTTPException):
            self.reply(502)

    def forward(self, state, port, data):
        # Verify the accepted socket belongs to the exact child before sending bytes.
        with matrix.verified_connection(state.process, port) as sock:
            connection = http.client.HTTPConnection("127.0.0.1", port, timeout=8)
            connection.auto_open = 0
            connection.sock = sock
            headers = {
                name: value for name, value in self.headers.items()
                if name.lower() not in {"x-devlab-fixture", "connection", "transfer-encoding"}
            }
            headers["Connection"] = "close"
            try:
                connection.request(self.command, self.path, body=data, headers=headers)
                response = connection.getresponse()
                body = response.read(1024 * 1024 + 1)
                if len(body) > 1024 * 1024:
                    raise ValueError("fixture response too large")
                self.reply(
                    response.status, body,
                    response.getheader("Content-Type", "application/json"),
                    response.getheader("Set-Cookie"), response.getheader("Content-Encoding"),
                )
            finally:
                connection.close()


class State:
    def __init__(self, mode, directory):
        self.mode = mode
        self.lock = threading.Lock()
        self.events = []
        self.signing_key = STANDALONE_SECRET if mode == "standalone" else ""
        self.gateway_token = secrets.token_hex(24)
        self.callback_path = "/status/" + secrets.token_hex(16)
        self.policy_path = directory / "callback-policy.json"
        self.policy_path.write_text('{"targets":[]}', encoding="utf-8")
        self.receiver = LocalServer(("127.0.0.1", 0), CallbackHandler)
        self.receiver.state = self
        self.callback_url = "http://127.0.0.1:" + str(self.receiver.server_port) + self.callback_path
        self.gateway = LocalServer(("127.0.0.1", 0), GatewayHandler)
        self.gateway.state = self
        self.origin = "http://127.0.0.1:" + str(self.gateway.server_port)
        self.threads = []

    def start(self):
        for server in (self.receiver, self.gateway):
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            self.threads.append(thread)

    def close(self):
        for server in (self.gateway, self.receiver):
            server.shutdown()
            server.server_close()
        for thread in self.threads:
            thread.join(timeout=3)


def package_path(path):
    candidate = path.resolve(strict=True)
    if (candidate / "node_modules" / "twilio" / "package.json").is_file():
        candidate = candidate / "node_modules" / "twilio"
    metadata = json.loads((candidate / "package.json").read_text(encoding="utf-8"))
    if metadata.get("name") != "twilio" or metadata.get("version") != "6.3.0":
        raise ValueError("the existing Twilio SDK package must be version 6.3.0")
    return candidate


def run_mode(mode, binary, sdk, directory):
    state = State(mode, directory)
    state.start()
    ui_port, sms_port = matrix.reserve_ports(2)
    state.ui_port, state.sms_port = ui_port, sms_port
    environment = {
        "PATH": os.environ.get("PATH", "/usr/bin:/bin:/usr/sbin:/sbin"),
        "HOME": str(directory),
        "TMPDIR": str(directory),
        "MP_DATABASE": str(directory / "fixture.db"),
        "MP_DISABLE_VERSION_CHECK": "1",
    }
    if mode == "standalone":
        environment.update({
            "MP_TWILIO_AUTH_TOKEN": STANDALONE_SECRET,
            "MP_SMS_QUEUE_HOLD": "2s",
            "MP_SMS_DEFAULT_VALIDITY": "1",
        })
    else:
        environment.update({
            "MP_LOCAL_AUTH": "1",
            "MP_LOCAL_ADMIN_PASSWORD": ADMIN_PASSWORD,
            "MP_LOCAL_PUBLIC_URL": state.origin,
            "MP_SCOPED_CALLBACK_POLICY_FILE": str(state.policy_path),
        })
    args = [
        str(binary), "--listen", "127.0.0.1:" + str(ui_port),
        "--twilio", "127.0.0.1:" + str(sms_port),
        "--smtp", "127.0.0.1:0", "--sendgrid=", "--oursms=", "--webhook=", "--pop3=",
        "--disable-version-check", "--smtp-disable-rdns",
    ]
    process = None
    try:
        with (directory / "server.log").open("wb") as log:
            process = subprocess.Popen(args, env=environment, cwd=directory, stdout=log, stderr=subprocess.STDOUT)
            state.process = process
            matrix.wait_for_owned_listeners(process, (ui_port, sms_port))
            sdk_environment = {
                "PATH": environment["PATH"],
                "HOME": str(directory),
                "TMPDIR": str(directory),
                "DEVLAB_FIXTURE_ORIGIN": state.origin,
                "DEVLAB_FIXTURE_TOKEN": state.gateway_token,
                "DEVLAB_FIXTURE_CALLBACK": state.callback_url,
                "DEVLAB_FIXTURE_MODE": mode,
                "DEVLAB_FIXTURE_SDK": str(sdk),
            }
            result = subprocess.run(
                ["node", str(ROOT / "scripts/fixtures/sms-queue-validity-sdk.cjs")],
                cwd=directory, env=sdk_environment, text=True, capture_output=True, timeout=90,
            )
            if result.returncode:
                raise RuntimeError(mode + " SDK fixture failed: " + result.stderr[-1500:])
            outcome = json.loads(result.stdout)
            if outcome.get("result") != "PASS" or outcome.get("mode") != mode:
                raise RuntimeError(mode + " SDK fixture returned an invalid result")
            print(json.dumps(outcome), flush=True)
    finally:
        if process is not None:
            if process.poll() is None:
                process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=5)
        state.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--binary", type=pathlib.Path, required=True, help="prebuilt native DevLab executable")
    parser.add_argument("--sdk", type=pathlib.Path, required=True, help="existing twilio@6.3.0 package or prefix")
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    if not binary.is_file() or not os.access(binary, os.X_OK):
        raise ValueError("the candidate must be an executable native binary")
    sdk = package_path(args.sdk)
    print(json.dumps({"binary_sha256": matrix.digest(binary), "sdk_version": "6.3.0"}), flush=True)
    with tempfile.TemporaryDirectory(prefix="devlab-sms-queue-sdk-") as root:
        for mode in ("standalone", "local"):
            directory = pathlib.Path(root) / mode
            directory.mkdir(mode=0o700)
            run_mode(mode, binary, sdk, directory)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda _signum, _frame: (_ for _ in ()).throw(KeyboardInterrupt()))
    try:
        main()
    except KeyboardInterrupt:
        raise SystemExit("Interrupted; disposable fixture processes were stopped")
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError, json.JSONDecodeError) as error:
        raise SystemExit("Fixture failed: " + str(error))
