#!/usr/bin/env python3
"""Run a paged SMTP/SMS assertion drill in isolated Docker containers."""
import argparse
import json
import secrets
import signal
import subprocess
import tempfile
from pathlib import Path

root = Path(__file__).resolve().parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--image", required=True, help="Locally built MIM DevLab image")
parser.add_argument("--tools-image", required=True, help="Local image with Python 3, Bash, curl and jq")
args = parser.parse_args()
suffix = secrets.token_hex(4)
name = "mim-devlab-correlation-" + suffix
client_name = "mim-devlab-correlation-client-" + suffix
password = secrets.token_urlsafe(24)
container = None


def stop(signum, _frame):
    raise SystemExit(128 + signum)


signal.signal(signal.SIGINT, stop)
signal.signal(signal.SIGTERM, stop)

with tempfile.TemporaryDirectory(prefix="correlation-pages-", dir=root) as directory:
    envfile = Path(directory) / "app.env"
    envfile.write_text("\n".join([
        "MP_LOCAL_AUTH=1", "MP_LOCAL_ADMIN_PASSWORD=" + password,
        "MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025", "MP_DATABASE=/tmp/devlab.db",
        "MP_UI_BIND_ADDR=127.0.0.1:8025", "MP_SMTP_BIND_ADDR=127.0.0.1:1025",
        "MP_TWILIO_BIND_ADDR=127.0.0.1:8200", "MP_WEBHOOK_BIND_ADDR=127.0.0.1:8300", "MP_SMTP_AUTH_ALLOW_INSECURE=1",
        "MP_DISABLE_VERSION_CHECK=1",
    ]) + "\n")
    envfile.chmod(0o600)
    try:
        start = subprocess.run([
            "docker", "run", "-d", "--rm", "--pull=never", "--name", name,
            "--network", "none", "--read-only", "--user", "65532:65532",
            "--tmpfs", "/tmp:rw,noexec,nosuid,size=32m,mode=1777", "--env-file", str(envfile),
            args.image, "--sendgrid", "", "--oursms", "",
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
            "--mount", f"type=bind,src={root / 'fixtures/correlation-page-client.py'},dst=/client.py,readonly",
            "--mount", f"type=bind,src={root / 'assert-captures.sh'},dst=/assert.sh,readonly",
            args.tools_image, "python3", "/client.py",
        ], input=json.dumps({"password": password}), capture_output=True, text=True, timeout=90)
        if client.returncode:
            raise RuntimeError("synthetic correlation client failed: " + client.stderr.replace(password, "[redacted]")[-2000:])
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
