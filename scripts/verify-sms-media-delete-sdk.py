#!/usr/bin/env python3
"""Exercise SMS media removal against a disposable native DevLab process."""

import argparse
import hashlib
import hmac
import http.client
import importlib.util
import json
import os
import pathlib
import re
import signal
import subprocess
import tempfile
import urllib.parse

ROOT = pathlib.Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("sms_queue_fixture", ROOT / "scripts/verify-sms-queue-validity-sdk.py")
fixture = importlib.util.module_from_spec(spec)
spec.loader.exec_module(fixture)
matrix = fixture.matrix

COLLECTION = f"/2010-04-01/Accounts/{fixture.ACCOUNT}/Messages.json"
MESSAGE = re.compile(rf"^/2010-04-01/Accounts/{fixture.ACCOUNT}/Messages/(?:SM|MM)[0-9a-f]{{32}}\.json$")
MEDIA = re.compile(rf"^/2010-04-01/Accounts/{fixture.ACCOUNT}/Messages/(?:SM|MM)[0-9a-f]{{32}}/Media(?:\.json|/ME[0-9a-f]{{32}}\.json)$")
REFERENCES = [
    "https://media.example.test/a?token=synthetic-a",
    "https://media.example.test/b",
    "https://media.example.test/a?token=synthetic-a",
]


class Gateway(fixture.GatewayHandler):
    def do_DELETE(self):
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
                challenge = urllib.parse.parse_qs(parsed.query).get("challenge", [])
                if len(challenge) != 1 or not re.fullmatch(r"[0-9a-f]{32}", challenge[0]):
                    return self.reply(400)
                material = challenge[0] + "|" + state.callback_url + "|standalone"
                proof = hmac.new(state.gateway_token.encode(), material.encode(), hashlib.sha256).hexdigest()
                return self.reply(200, json.dumps({"proof": proof}).encode())
            if parsed.path == COLLECTION and self.command == "POST" and not parsed.query:
                form = urllib.parse.parse_qs(data.decode("utf-8"), keep_blank_values=True)
                if set(form) != {"From", "To", "Body", "MediaUrl"} or form["From"] != ["+15550001111"] or form["To"] != ["+15552223333"] or form["Body"] != ["x" * 300] or form["MediaUrl"] != REFERENCES:
                    return self.reply(400)
            elif MESSAGE.fullmatch(parsed.path) and self.command == "GET" and not data and not parsed.query:
                pass
            elif MEDIA.fullmatch(parsed.path) and self.command in ("GET", "DELETE") and not data:
                query = urllib.parse.parse_qs(parsed.query, keep_blank_values=True)
                listing = parsed.path.endswith("/Media.json")
                if (self.command == "DELETE" and (listing or parsed.query)) or (not listing and parsed.query) or set(query) - {"Page", "PageSize"}:
                    return self.reply(400)
            else:
                return self.reply(404)
            self.forward(state, state.sms_port, data)
        except (OSError, RuntimeError, ValueError, UnicodeError, http.client.HTTPException):
            self.reply(502)


def run(binary, sdk, directory):
    fixture.GatewayHandler = Gateway
    state = fixture.State("standalone", directory)
    state.start()
    ui_port, sms_port = matrix.reserve_ports(2)
    state.ui_port, state.sms_port = ui_port, sms_port
    environment = {
        "PATH": os.environ.get("PATH", "/usr/bin:/bin:/usr/sbin:/sbin"),
        "HOME": str(directory), "TMPDIR": str(directory),
        "MP_DATABASE": str(directory / "fixture.db"), "MP_DISABLE_VERSION_CHECK": "1",
        "MP_TWILIO_AUTH_TOKEN": fixture.STANDALONE_SECRET,
    }
    args = [
        str(binary), "--listen", "127.0.0.1:" + str(ui_port),
        "--twilio", "127.0.0.1:" + str(sms_port),
        "--smtp", "127.0.0.1:0", "--sendgrid=", "--oursms=", "--webhook=", "--pop3=",
        "--disable-version-check", "--smtp-disable-rdns",
    ]
    process = None
    try:
        for phase in ("before-restart", "after-restart"):
            with (directory / "server.log").open("ab") as log:
                process = subprocess.Popen(args, env=environment, cwd=directory, stdout=log, stderr=subprocess.STDOUT)
                state.process = process
                matrix.wait_for_owned_listeners(process, (ui_port, sms_port))
                js_env = {
                    "PATH": environment["PATH"], "HOME": str(directory), "TMPDIR": str(directory),
                    "DEVLAB_FIXTURE_ORIGIN": state.origin, "DEVLAB_FIXTURE_TOKEN": state.gateway_token,
                    "DEVLAB_FIXTURE_CALLBACK": state.callback_url, "DEVLAB_FIXTURE_SDK": str(sdk),
                    "DEVLAB_FIXTURE_PHASE": phase, "DEVLAB_FIXTURE_STATE": str(directory / "state.json"),
                }
                result = subprocess.run(
                    ["node", str(ROOT / "scripts/fixtures/sms-media-delete-sdk.cjs")],
                    cwd=directory, env=js_env, text=True, capture_output=True, timeout=60,
                )
                if result.returncode:
                    raise RuntimeError(phase + " SDK fixture failed: " + result.stderr[-1000:])
                outcome = json.loads(result.stdout)
                if outcome != {"result": "PASS", "phase": phase}:
                    raise RuntimeError("Unexpected SDK fixture result")
                print(json.dumps(outcome), flush=True)
            process.terminate()
            process.wait(timeout=5)
            process = None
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
    parser.add_argument("--binary", required=True, type=pathlib.Path, help="prebuilt native DevLab executable")
    parser.add_argument("--sdk", required=True, type=pathlib.Path, help="existing twilio@6.3.0 package or prefix")
    args = parser.parse_args()
    binary = args.binary.resolve(strict=True)
    if not binary.is_file() or not os.access(binary, os.X_OK):
        raise ValueError("the candidate must be an executable native binary")
    sdk = fixture.package_path(args.sdk)
    print(json.dumps({"binary_sha256": matrix.digest(binary), "sdk_version": "6.3.0"}), flush=True)
    with tempfile.TemporaryDirectory(prefix="devlab-sms-media-sdk-") as root:
        run(binary, sdk, pathlib.Path(root))


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda _signum, _frame: (_ for _ in ()).throw(KeyboardInterrupt()))
    try:
        main()
    except KeyboardInterrupt:
        raise SystemExit("Interrupted; disposable fixture processes were stopped")
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError, json.JSONDecodeError) as error:
        raise SystemExit("Fixture failed: " + str(error))
