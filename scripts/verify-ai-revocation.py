#!/usr/bin/env python3
"""Check in-flight AI token revocation using isolated Docker containers."""
import argparse
import http.cookiejar
import http.server
import json
import secrets
import signal
import smtplib
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
from email.message import EmailMessage
from pathlib import Path


def run_client():
    settings = json.load(sys.stdin)
    origin = "http://127.0.0.1:8025"

    class NoRedirect(urllib.request.HTTPRedirectHandler):
        def redirect_request(self, req, fp, code, msg, headers, newurl):
            return None

    admin = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()), NoRedirect())
    service = urllib.request.build_opener(urllib.request.ProxyHandler({}))

    def request(client, method, path, data=None, form=False, expected=200, token=None):
        headers = {"Origin": origin}
        body = None
        if data is not None:
            body = urllib.parse.urlencode(data).encode() if form else json.dumps(data).encode()
            headers["Content-Type"] = "application/x-www-form-urlencoded" if form else "application/json"
        if token:
            headers["Authorization"] = "Bearer " + token
        req = urllib.request.Request(origin + path, data=body, headers=headers, method=method)
        try:
            response = client.open(req, timeout=10)
        except urllib.error.HTTPError as error:
            response = error
        with response:
            status, result = response.status, response.read()
        if status != expected:
            raise RuntimeError(f"{path}: HTTP {status}, expected {expected}")
        return json.loads(result) if result and 200 <= status < 300 else None

    for _ in range(100):
        try:
            request(admin, "GET", "/readyz")
            break
        except (OSError, urllib.error.URLError):
            time.sleep(0.2)
    else:
        raise RuntimeError("isolated application readiness timed out")

    request(admin, "POST", "/auth/login", {"username": "admin", "password": settings["password"]}, form=True, expected=303)
    group = request(admin, "POST", "/api/v1/groups", {"name": "AI revocation"}, expected=201)["id"]
    project = request(admin, "POST", f"/api/v1/groups/{group}/projects", {"name": "Synthetic project"}, expected=201)["id"]
    environment = request(admin, "GET", f"/api/v1/projects/{project}/environments")["environments"][0]["id"]
    base = f"/api/v1/environments/{environment}"
    issued = request(admin, "POST", base + "/tokens", {"name": "Synthetic client", "role": "developer", "ttl_seconds": 3600}, expected=201)
    token = issued["secret"]
    message = EmailMessage()
    message["From"], message["To"], message["Subject"] = "sender@example.test", "recipient@example.test", "Synthetic AI"
    message.set_content("selected synthetic content")
    with smtplib.SMTP("127.0.0.1", 1025, timeout=10) as smtp:
        smtp.login("mpt_" + issued["token"]["id"], issued["secret"])
        smtp.send_message(message)
    records = request(admin, "GET", base + "/messages")["messages"]
    if len(records) != 1:
        raise RuntimeError("synthetic email was not captured")
    message_id = records[0]["ID"]

    class Provider(http.server.BaseHTTPRequestHandler):
        def log_message(self, *_args):
            pass

        def do_POST(self):
            try:
                payload = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))))
                if self.path != "/v1/chat/completions" or payload.get("model") != "synthetic" or "selected synthetic content" not in json.dumps(payload):
                    raise RuntimeError("provider received unexpected synthetic input")
                self.server.calls += 1
                if self.server.revoke:
                    request(admin, "DELETE", base + "/tokens/" + issued["token"]["id"], expected=204)
                body = b'{"choices":[{"finish_reason":"stop","message":{"content":"synthetic summary"}}]}'
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
            except Exception as error:
                self.server.error = str(error)
                self.send_error(500)

    provider = http.server.ThreadingHTTPServer(("127.0.0.1", 9101), Provider)
    provider.calls, provider.revoke, provider.error = 0, False, None
    thread = threading.Thread(target=provider.serve_forever, daemon=True)
    thread.start()
    try:
        path = base + "/messages/" + message_id + "/summary"
        result = request(service, "POST", path, token=token)
        if result.get("summary") != "synthetic summary":
            raise RuntimeError("active service token did not receive the synthetic summary")
        provider.revoke = True
        request(service, "POST", path, expected=404, token=token)
        if provider.error or provider.calls != 2:
            raise RuntimeError("synthetic provider did not complete both requests")
        request(service, "GET", base + "/messages", expected=401, token=token)
        request(admin, "DELETE", base + "/messages/" + message_id, expected=204)
        if request(admin, "GET", base + "/messages")["messages"]:
            raise RuntimeError("synthetic capture remains")
        print("PASS: active AI summary, in-flight service-token revocation, denied reuse and cleanup")
    finally:
        provider.shutdown()
        provider.server_close()
        thread.join(timeout=5)


def run_host(args):
    root = Path(__file__).resolve().parent
    suffix = secrets.token_hex(4)
    name, client_name = "mim-devlab-ai-" + suffix, "mim-devlab-ai-client-" + suffix
    password = secrets.token_urlsafe(24)
    container = None
    with tempfile.TemporaryDirectory(prefix="ai-revocation-", dir=root) as directory:
        envfile = Path(directory) / "app.env"
        envfile.write_text("\n".join([
            "MP_LOCAL_AUTH=1", "MP_LOCAL_ADMIN_PASSWORD=" + password,
            "MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025", "MP_DATABASE=/tmp/devlab.db",
            "MP_UI_BIND_ADDR=127.0.0.1:8025", "MP_SMTP_BIND_ADDR=127.0.0.1:1025",
            "MP_SMTP_AUTH_ALLOW_INSECURE=1", "MP_DISABLE_VERSION_CHECK=1",
            "MP_AI_BASE_URL=http://127.0.0.1:9101/v1", "MP_AI_MODEL=synthetic",
        ]) + "\n")
        envfile.chmod(0o600)
        try:
            start = subprocess.run([
                "docker", "run", "-d", "--rm", "--pull=never", "--name", name,
                "--network", "none", "--read-only", "--user", "65532:65532",
                "--tmpfs", "/tmp:rw,noexec,nosuid,size=32m,mode=1777", "--env-file", str(envfile),
                args.image, "--sendgrid", "", "--twilio", "", "--oursms", "", "--webhook", "",
            ], capture_output=True, text=True, timeout=30)
            if start.returncode:
                raise RuntimeError("isolated application container could not start")
            container = start.stdout.strip()
            network = subprocess.run(["docker", "inspect", container, "--format", "{{.HostConfig.NetworkMode}}"], capture_output=True, text=True, timeout=10)
            if network.returncode or network.stdout.strip() != "none":
                raise RuntimeError("application network isolation was not confirmed")
            client = subprocess.run([
                "docker", "run", "--rm", "-i", "--pull=never", "--name", client_name,
                "--network", "container:" + container, "--read-only", "--cap-drop", "ALL",
                "--security-opt", "no-new-privileges", "--tmpfs", "/tmp:rw,noexec,nosuid,size=8m,mode=1777",
                "--mount", f"type=bind,src={Path(__file__).resolve()},dst=/client.py,readonly",
                args.tools_image, "python3", "/client.py", "--client",
            ], input=json.dumps({"password": password}), capture_output=True, text=True, timeout=90)
            if client.returncode:
                raise RuntimeError("synthetic AI client failed: " + client.stderr.replace(password, "[redacted]")[-2000:])
            print(client.stdout.strip())
        finally:
            cleanup_errors = []
            client_state = subprocess.run(["docker", "inspect", client_name, "--format", "{{.State.Running}}"], capture_output=True, text=True, timeout=10)
            if client_state.returncode == 0 and client_state.stdout.strip() == "true":
                stopped = subprocess.run(["docker", "stop", "--time", "5", client_name], capture_output=True, text=True, timeout=15)
                if stopped.returncode:
                    cleanup_errors.append("client container")
            if container:
                stopped = subprocess.run(["docker", "stop", "--time", "5", container], capture_output=True, text=True, timeout=15)
                if stopped.returncode:
                    cleanup_errors.append("application container")
            if cleanup_errors:
                raise RuntimeError("isolated test cleanup failed for " + ", ".join(cleanup_errors))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--image", help="Locally built MIM DevLab image")
    parser.add_argument("--tools-image", default="golang:1.25.14", help="Local image with Python 3")
    parser.add_argument("--client", action="store_true", help=argparse.SUPPRESS)
    args = parser.parse_args()
    if args.client:
        run_client()
    else:
        if not args.image:
            parser.error("--image is required")
        signal.signal(signal.SIGINT, lambda signum, _frame: sys.exit(128 + signum))
        signal.signal(signal.SIGTERM, lambda signum, _frame: sys.exit(128 + signum))
        run_host(args)
