#!/usr/bin/env python3
"""Check an immutable Senaei SMS service against a disposable open workspace."""

import argparse
import hashlib
import json
import secrets
import signal
import subprocess
import tempfile
import time
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
LEGACY_ENVIRONMENT = "__messagepit_legacy_environment__"
SOURCE_FILES = (
    "app/helpers.php",
    "app/Services/Sms/SmsServiceInterface.php",
    "app/Services/Sms/SmsService.php",
)


def command(args, *, cwd=None, data=None, timeout=60):
    result = subprocess.run(args, cwd=cwd, input=data, capture_output=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError(f"{args[0]} {args[1]} failed with exit code {result.returncode}")
    return result.stdout


def status_digest(repo):
    status = command(["git", "status", "--porcelain=v1", "-z"], cwd=repo)
    return hashlib.sha256(status).hexdigest()


def selected_digest(repo):
    digest = hashlib.sha256()
    for name in (*SOURCE_FILES, "composer.json", "composer.lock", "vendor/autoload.php", "vendor/composer/installed.json"):
        digest.update(name.encode() + b"\0")
        digest.update((repo / name).read_bytes())
    return digest.hexdigest()


def interrupted(signum, _frame):
    raise SystemExit(128 + signum)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--app-repository", type=Path, required=True)
    parser.add_argument("--source-ref", required=True)
    parser.add_argument("--php-image", default="php:8.3-cli-alpine3.23")
    parser.add_argument("--go-image", default="golang:1.25.14")
    args = parser.parse_args()
    repo = args.app_repository.resolve()
    vendor = (repo / "vendor").resolve()
    if not (vendor / "autoload.php").is_file():
        raise RuntimeError("The selected application needs an existing read-only vendor directory")
    ref = command(["git", "rev-parse", "--verify", "--end-of-options", args.source_ref + "^{commit}"], cwd=repo).decode().strip()
    before = status_digest(repo)
    selected_before = selected_digest(repo)
    app = "mim-devlab-open-senaei-" + secrets.token_hex(6)
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    signal.signal(signal.SIGTERM, interrupted)
    started = False

    with tempfile.TemporaryDirectory(prefix="senaei-open-sms-", dir=ROOT.parent) as directory:
        temp = Path(directory)
        for name in SOURCE_FILES:
            data = command(["git", "show", ref + ":" + name], cwd=repo)
            target = temp / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)
        service_hash = hashlib.sha256((temp / SOURCE_FILES[-1]).read_bytes()).hexdigest()
        state = temp / "state"
        state.mkdir(mode=0o700)

        def start(default_environment=""):
            nonlocal started
            flags = [
                "docker", "run", "-d", "--rm", "--pull=never", "--name", app,
                "-p", "127.0.0.1::8025", "-p", "127.0.0.1::8201",
                "-v", f"{ROOT}:/src:ro",
                "-v", f"{state}:/state",
                "-v", f"{ROOT.parent / 'messagepit-go-mod'}:/go/pkg/mod:ro",
                "-v", f"{ROOT.parent / 'messagepit-go-build'}:/root/.cache/go-build",
                "-w", "/src", "-e", "MP_OPEN_WORKSPACE=true", "-e", "MP_DISABLE_VERSION_CHECK=1",
                "-e", "MP_DATABASE=/state/devlab.db", "-e", "GOPROXY=off", "-e", "GOSUMDB=off",
            ]
            if default_environment:
                flags.extend(["-e", "MP_OPEN_CAPTURE_ENVIRONMENT=" + default_environment])
            flags.extend([
                args.go_image, "go", "run", ".", "--listen", "0.0.0.0:8025", "--smtp", "127.0.0.1:1025",
                "--sendgrid", "", "--twilio", "", "--oursms", "0.0.0.0:8201", "--webhook", "",
            ])
            command(flags)
            started = True
            port = command(["docker", "port", app, "8025/tcp"]).decode().strip().rsplit(":", 1)[-1]
            base = "http://127.0.0.1:" + str(int(port))
            sms_port = command(["docker", "port", app, "8201/tcp"]).decode().strip().rsplit(":", 1)[-1]
            sms_base = "http://127.0.0.1:" + str(int(sms_port))
            deadline = time.monotonic() + 30
            while time.monotonic() < deadline:
                try:
                    with opener.open(base + "/readyz", timeout=2) as response:
                        if response.status == 200:
                            return base, sms_base
                except (OSError, urllib.error.URLError):
                    time.sleep(0.2)
            raise RuntimeError("Disposable DevLab runtime did not become ready")

        def stop():
            nonlocal started
            if started:
                command(["docker", "stop", "--time", "5", app])
                started = False

        def api(base, method, path, data=None, headers=None):
            content = json.dumps(data).encode() if data is not None else None
            request_headers = {"Content-Type": "application/json"} if content is not None else {}
            request_headers.update(headers or {})
            request = urllib.request.Request(base + path, data=content, headers=request_headers, method=method)
            try:
                response = opener.open(request, timeout=5)
            except urllib.error.HTTPError as error:
                response = error
            with response:
                body = response.read()
                return response.status, json.loads(body) if body else None

        def expected(base, method, path, data=None, status=200, headers=None):
            actual, body = api(base, method, path, data, headers)
            if actual != status:
                raise RuntimeError(f"Synthetic API request returned {actual}, expected {status}")
            return body

        def client(token, destinations, body):
            payload = json.dumps({"destinations": destinations, "body": body}).encode()
            flags = [
                "docker", "run", "--rm", "-i", "--pull=never", "--network", "container:" + app,
                "-v", f"{vendor}:/app/vendor:ro", "-v", f"{temp / 'app'}:/app/app:ro",
                "-v", f"{ROOT / 'scripts/fixtures/senaei-open-sms-client.php'}:/client.php:ro",
                "-e", "SMS_BASE_URL=http://127.0.0.1:8201/msgs/sms", "-e", "SMS_SRC=MIM-TEST",
                "-e", "SMS_TOKEN=" + token, "-e", "OTEL_PHP_DISABLED_INSTRUMENTATIONS=all",
                "-e", "HTTP_PROXY=", "-e", "HTTPS_PROXY=", "-e", "ALL_PROXY=",
                "-e", "http_proxy=", "-e", "https_proxy=", "-e", "all_proxy=",
                args.php_image, "php", "-d", "display_errors=stderr", "/client.php",
            ]
            result = json.loads(command(flags, data=payload, timeout=30))
            if result != {"success": True}:
                raise RuntimeError("The selected Senaei SMS service did not report success")

        try:
            base, sms_base = start()
            group = expected(base, "POST", "/api/v1/groups", {"name": "Synthetic open SMS"}, 201)["id"]
            environments = []
            for name in ("A", "B"):
                project = expected(base, "POST", f"/api/v1/groups/{group}/projects", {"name": name}, 201)["id"]
                environments.append(expected(base, "GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"])
            client("", ["+15550000001"], "Synthetic default capture")
            legacy = expected(base, "GET", f"/api/v1/environments/{LEGACY_ENVIRONMENT}/sms")["messages"]
            if len(legacy) != 1 or expected(base, "GET", f"/api/v1/environments/{environments[0]}/sms")["messages"]:
                raise RuntimeError("Unconfigured open capture did not use the default environment")
            print("PASS: selected Senaei service captured without a token in the default environment", flush=True)
            stop()
            base, sms_base = start(environments[0])
            body = "  Synthetic OTP: 123456\nSecond line  "
            client("", ["+15550000001", "+15550000002"], body)
            client("synthetic-ignored-token", ["+15550000003"], "Synthetic placeholder token")
            first = expected(base, "GET", f"/api/v1/environments/{environments[0]}/sms")["messages"]
            second = expected(base, "GET", f"/api/v1/environments/{environments[1]}/sms")["messages"]
            if len(first) != 3 or second or sum(item["Body"] == body for item in first) != 2:
                raise RuntimeError("Configured open capture did not preserve its environment or message body")
            print("PASS: configured default selected the intended project without application source changes", flush=True)
            message = {"src": "MIM-TEST", "dests": ["+15550000004"], "body": "Synthetic explicit header"}
            expected(sms_base, "POST", "/msgs/sms", message, 202, {"X-DevLab-Environment": environments[1]})
            expected(sms_base, "POST", "/msgs/sms", message, 400, {"X-DevLab-Environment": "unknown"})
            first = expected(base, "GET", f"/api/v1/environments/{environments[0]}/sms")["messages"]
            second = expected(base, "GET", f"/api/v1/environments/{environments[1]}/sms")["messages"]
            if len(first) != 3 or len(second) != 1:
                raise RuntimeError("Explicit or unknown environment selection changed the wrong project")
            print("PASS: an explicit environment header selected another project and an unknown one was rejected", flush=True)
            print("PASS: selected service accepted both empty and synthetic placeholder tokens in open mode", flush=True)
        finally:
            stop()
            if status_digest(repo) != before or selected_digest(repo) != selected_before:
                raise RuntimeError("The application worktree status or selected files changed during the test")
        print("PASS: application status and selected source/dependency files remained unchanged", flush=True)
        print("Selected application commit:", ref, "SMS service SHA-256:", service_hash, flush=True)


if __name__ == "__main__":
    try:
        main()
    except (OSError, RuntimeError, subprocess.TimeoutExpired, ValueError) as error:
        raise SystemExit(str(error)) from None
