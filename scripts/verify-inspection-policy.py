#!/usr/bin/env python3
"""Run an inspection-policy drill in a Docker network with no connectivity."""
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
parser.add_argument("--tools-image", default="golang:1.25.14", help="Local image with Python 3")
args = parser.parse_args()
suffix = secrets.token_hex(4)
name = "mim-devlab-inspection-" + suffix
client_name = "mim-devlab-inspection-client-" + suffix
password = secrets.token_urlsafe(24)
container = None


def stop(signum, _frame):
    raise SystemExit(128 + signum)


signal.signal(signal.SIGINT, stop)
signal.signal(signal.SIGTERM, stop)

with tempfile.TemporaryDirectory(prefix="inspection-policy-", dir=root) as directory:
    envfile = Path(directory) / "app.env"
    envfile.write_text("\n".join([
        "MP_LOCAL_AUTH=1", "MP_LOCAL_ADMIN_PASSWORD=" + password,
        "MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025", "MP_DATABASE=/tmp/devlab.db",
        "MP_UI_BIND_ADDR=127.0.0.1:8025", "MP_SMTP_BIND_ADDR=127.0.0.1:1025",
        "MP_SMTP_AUTH_ALLOW_INSECURE=1", "MP_DISABLE_VERSION_CHECK=1",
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
            "docker", "run", "--rm", "-i", "--pull=never", "--name", client_name, "--network", "container:" + container,
            "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
            "--tmpfs", "/tmp:rw,noexec,nosuid,size=8m,mode=1777",
            "--mount", f"type=bind,src={root / 'fixtures/inspection-policy-client.py'},dst=/client.py,readonly",
            args.tools_image, "python3", "/client.py",
        ], input=json.dumps({"password": password}), capture_output=True, text=True, timeout=90)
        if client.returncode:
            raise RuntimeError("synthetic inspection client failed: " + client.stderr.replace(password, "[redacted]")[-2000:])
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
