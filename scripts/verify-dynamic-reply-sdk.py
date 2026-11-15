#!/usr/bin/env python3
"""Exercise the installed email SDK against an owned disposable native process."""

import argparse
import hashlib
import hmac
import http.client
import importlib.util
import json
import os
import pathlib
import re
import secrets
import signal
import subprocess
import tempfile
import threading
import urllib.parse

ROOT = pathlib.Path(__file__).resolve().parents[1]
ADMIN_PASSWORD = "synthetic-dynamic-reply-admin-password"
spec = importlib.util.spec_from_file_location("queue_sdk_fixture", ROOT / "scripts/verify-sms-queue-validity-sdk.py")
common = importlib.util.module_from_spec(spec)
spec.loader.exec_module(common)
matrix = common.matrix

SCOPE = r"[A-Za-z0-9_-]+"
UI_ROUTES = (
    (re.compile(r"^/auth/login$"), {"POST"}),
    (re.compile(r"^/api/v1/groups$"), {"POST"}),
    (re.compile(rf"^/api/v1/groups/{SCOPE}/projects$"), {"POST"}),
    (re.compile(rf"^/api/v1/projects/{SCOPE}/environments$"), {"GET"}),
    (re.compile(rf"^/api/v1/environments/{SCOPE}/(?:tokens|email-templates)$"), {"POST"}),
    (re.compile(rf"^/api/v1/environments/{SCOPE}/messages(?:/{SCOPE}(?:/raw)?)?$"), {"GET"}),
)


class Gateway(common.GatewayHandler):
    def handle_request(self):
        state = self.server.state
        if not hmac.compare_digest(self.headers.get("X-DevLab-Fixture", ""), state.gateway_token):
            return self.reply(403)
        try:
            target = urllib.parse.urlsplit(self.path)
            if target.scheme or target.netloc or target.fragment:
                return self.reply(400)
            data = self.read_body()
            if target.path == "/__fixture/attest" and self.command == "GET":
                challenge = urllib.parse.parse_qs(target.query).get("challenge", [])
                if len(challenge) != 1 or not re.fullmatch(r"[0-9a-f]{32}", challenge[0]):
                    return self.reply(400)
                material = challenge[0] + "|" + state.mode
                proof = hmac.new(state.gateway_token.encode(), material.encode(), hashlib.sha256).hexdigest()
                return self.reply(200, json.dumps({"proof": proof}).encode())
            if target.path == "/v3/mail/send" and self.command == "POST" and not target.query:
                backend = state.capture_port
            elif any(pattern.fullmatch(target.path) and self.command in methods for pattern, methods in UI_ROUTES):
                if target.query and not (target.path.endswith("/raw") and target.query == "dl=1"):
                    return self.reply(400)
                backend = state.ui_port
            else:
                return self.reply(404)
            self.forward(state, backend, data)
        except (OSError, RuntimeError, ValueError, UnicodeError, http.client.HTTPException):
            self.reply(502)


class State:
    def __init__(self, mode):
        self.mode = mode
        self.gateway_token = secrets.token_hex(24)
        self.gateway = common.LocalServer(("127.0.0.1", 0), Gateway)
        self.gateway.state = self
        self.origin = "http://127.0.0.1:" + str(self.gateway.server_port)
        self.thread = threading.Thread(target=self.gateway.serve_forever, daemon=True)

    def start(self):
        self.thread.start()

    def close(self):
        self.gateway.shutdown()
        self.gateway.server_close()
        self.thread.join(timeout=3)


def sdk_prefix(path):
    candidate = path.resolve(strict=True)
    package = candidate / "node_modules/@sendgrid/mail/package.json"
    metadata = json.loads(package.read_text(encoding="utf-8"))
    if metadata.get("name") != "@sendgrid/mail" or metadata.get("version") != "8.1.6":
        raise ValueError("the existing SDK prefix must contain @sendgrid/mail 8.1.6")
    if not (candidate / "node_modules/@sendgrid/client/package.json").is_file():
        raise ValueError("the existing SDK prefix must include @sendgrid/client")
    return candidate


def run_mode(mode, binary, sdk, directory):
    state = State(mode)
    state.start()
    process = None
    try:
        state.ui_port, state.capture_port = matrix.reserve_ports(2)
        env = {
            "PATH": os.environ.get("PATH", "/usr/bin:/bin:/usr/sbin:/sbin"),
            "HOME": str(directory), "TMPDIR": str(directory),
            "MP_DATABASE": str(directory / "fixture.db"), "MP_DISABLE_VERSION_CHECK": "1",
        }
        if mode == "local":
            env.update({
                "MP_LOCAL_AUTH": "1", "MP_LOCAL_ADMIN_PASSWORD": ADMIN_PASSWORD,
                "MP_LOCAL_PUBLIC_URL": state.origin, "MP_ALLOW_INSECURE_HTTP": "true",
            })
        else:
            env["MP_OPEN_WORKSPACE"] = "1"
        args = [
            str(binary), "--listen", "127.0.0.1:" + str(state.ui_port),
            "--sendgrid", "127.0.0.1:" + str(state.capture_port),
            "--smtp", "127.0.0.1:0", "--twilio=", "--oursms=", "--webhook=", "--pop3=",
            "--disable-version-check", "--smtp-disable-rdns",
        ]
        with (directory / "server.log").open("wb") as log:
            process = subprocess.Popen(args, env=env, cwd=directory, stdout=log, stderr=subprocess.STDOUT)
            state.process = process
            matrix.wait_for_owned_listeners(process, (state.ui_port, state.capture_port))
            js_env = {
                "PATH": env["PATH"], "HOME": str(directory), "TMPDIR": str(directory),
                "DEVLAB_FIXTURE_ORIGIN": state.origin, "DEVLAB_FIXTURE_TOKEN": state.gateway_token,
                "DEVLAB_FIXTURE_MODE": mode, "DEVLAB_FIXTURE_SDK": str(sdk),
            }
            result = subprocess.run(
                ["node", str(ROOT / "scripts/fixtures/dynamic-reply-sdk.cjs")],
                cwd=directory, env=js_env, text=True, capture_output=True, timeout=90,
            )
            if result.returncode:
                raise RuntimeError(mode + " SDK fixture failed: " + result.stderr[-1500:])
            outcome = json.loads(result.stdout)
            if outcome != {"result": "PASS", "mode": mode}:
                raise RuntimeError("unexpected SDK fixture result")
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
    parser.add_argument("--sdk", type=pathlib.Path, required=True, help="existing SDK prefix")
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    if not binary.is_file() or not os.access(binary, os.X_OK):
        raise ValueError("the candidate must be an executable native binary")
    sdk = sdk_prefix(args.sdk)
    print(json.dumps({"binary_sha256": matrix.digest(binary), "sdk_version": "8.1.6"}), flush=True)
    with tempfile.TemporaryDirectory(prefix="devlab-dynamic-reply-sdk-") as root:
        for mode in ("open", "local"):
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
