#!/usr/bin/env python3
"""Verify shared and standalone metrics exposure in isolated Docker networks."""
import argparse
import json
import secrets
import signal
import subprocess
import tempfile
import time
from pathlib import Path

root = Path(__file__).resolve().parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--image", required=True, help="Locally built MIM DevLab image")
parser.add_argument("--tools-image", required=True, help="Local image with Python 3")
parser.add_argument("--verify-values", action="store_true", help="Also verify values across real 15-second updater intervals")
args = parser.parse_args()
suffix = secrets.token_hex(8)
network = "mim-devlab-metrics-test-" + suffix
password = secrets.token_urlsafe(24)
owner_label = "org.mim.devlab.metrics-test=" + suffix
pending_signal = 0


def stop(signum, _frame):
    global pending_signal
    # Let a bounded Docker command finish so its resources are visible to cleanup.
    pending_signal = signum


signal.signal(signal.SIGINT, stop)
signal.signal(signal.SIGTERM, stop)


def check_signal():
    global pending_signal
    if pending_signal:
        signum, pending_signal = pending_signal, 0
        raise SystemExit(128 + signum)


def run(command, data=None, timeout=30, check=True):
    check_signal()
    try:
        result = subprocess.run(command, input=data, text=True, capture_output=True, timeout=timeout, start_new_session=True)
    except BaseException:
        check_signal()
        raise
    check_signal()
    if check and result.returncode:
        raise RuntimeError(f"{command[0]} {command[1]} failed ({result.returncode})")
    return result


def running(name):
    result = run(["docker", "inspect", name, "--format", "{{.State.Running}}"], check=False)
    return result.returncode == 0 and result.stdout.strip() == "true"


def probe(network_mode, url):
    source = """import json,sys,urllib.error,urllib.request
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
try: response=opener.open(sys.stdin.read(),timeout=2)
except urllib.error.HTTPError as error: response=error
except (urllib.error.URLError,OSError): print(json.dumps({'status':-1})); raise SystemExit
with response: print(json.dumps({'status':response.status,'metrics':b'messagepit_' in response.read()}))
"""
    result = run(["docker", "run", "--rm", "-i", "--pull=never", "--label", owner_label, "--network", network_mode,
                  "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                  args.tools_image, "python3", "-c", source], data=url, timeout=15)
    return json.loads(result.stdout)


with tempfile.TemporaryDirectory(prefix="metrics-boundary-", dir=root) as directory:
    temp = Path(directory)

    def launch(label, shared, listen):
        name = "mim-devlab-metrics-" + label + "-" + suffix
        envfile = temp / (label + ".env")
        values = ["MP_DATABASE=/tmp/devlab.db", "MP_UI_BIND_ADDR=0.0.0.0:8025",
                  "MP_SMTP_BIND_ADDR=127.0.0.1:1025", "MP_DISABLE_VERSION_CHECK=1",
                  "MP_ENABLE_PROMETHEUS=" + listen]
        if shared:
            values.extend(["MP_LOCAL_AUTH=1", "MP_LOCAL_ADMIN_PASSWORD=" + password,
                           "MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025", "MP_SMTP_AUTH_ALLOW_INSECURE=1"])
        envfile.write_text("\n".join(values) + "\n")
        envfile.chmod(0o600)
        run(["docker", "run", "-d", "--pull=never", "--label", owner_label, "--name", name, "--network", network,
             "--read-only", "--user", "65532:65532", "--tmpfs", "/tmp:rw,noexec,nosuid,size=32m,mode=1777",
             "--env-file", str(envfile), args.image, "--sendgrid", "", "--twilio", "", "--oursms", "", "--webhook", ""])
        return name

    def await_http(name, network_mode, url):
        deadline = time.monotonic() + 20
        while time.monotonic() < deadline:
            if not running(name):
                raise RuntimeError("synthetic application exited before readiness")
            result = probe(network_mode, url)
            if result["status"] != -1:
                return result
            time.sleep(0.2)
        raise RuntimeError("synthetic application readiness timed out")

    try:
        run(["docker", "network", "create", "--internal", "--label", owner_label, network])
        if run(["docker", "network", "inspect", network, "--format", "{{.Internal}}" ]).stdout.strip() != "true":
            raise RuntimeError("test network is not internal")

        if args.verify_values:
            values_app = launch("values", False, "0.0.0.0:9090")
            await_http(values_app, network, f"http://{values_app}:8025/readyz")
            await_http(values_app, "container:" + values_app, "http://127.0.0.1:9090/metrics")
            client = run(["docker", "run", "--rm", "-i", "--pull=never", "--label", owner_label,
                          "--network", "container:" + values_app, "--read-only", "--cap-drop", "ALL",
                          "--security-opt", "no-new-privileges", "--mount",
                          f"type=bind,src={root / 'fixtures/prometheus-values-client.py'},dst=/client.py,readonly",
                          args.tools_image, "python3", "/client.py"], timeout=60, check=False)
            if client.returncode:
                known = [reason for reason in ("initial uptime is implausibly large", "first SMTP capture was not counted correctly", "SMTP counters increased during an idle refresh", "second SMTP capture was not counted correctly") if reason in client.stderr]
                raise RuntimeError("metrics value drill failed" + (": " + "; ".join(known) if known else ""))
            print(client.stdout.strip(), flush=True)

        wildcard = launch("wildcard", True, "0.0.0.0:9090")
        deadline = time.monotonic() + 15
        while time.monotonic() < deadline and running(wildcard):
            result = probe(network, f"http://{wildcard}:9090/metrics")
            if result["status"] == 200:
                raise RuntimeError("shared wildcard started and accepted an unauthenticated remote metrics request")
            time.sleep(0.2)
        if running(wildcard):
            raise RuntimeError("unsafe shared wildcard listener did not fail at startup")
        state = run(["docker", "inspect", wildcard, "--format", "{{.State.ExitCode}}"]).stdout.strip()
        logs = run(["docker", "logs", wildcard], check=False)
        if state == "0" or "[prometheus]" not in logs.stdout + logs.stderr or "loopback" not in logs.stdout + logs.stderr:
            raise RuntimeError("shared wildcard failed for an unexpected reason")
        print(f"PASS: shared wildcard metrics configuration fails at startup (test {suffix})", flush=True)

        loopback = launch("loopback", True, "127.0.0.1:9090")
        local = await_http(loopback, "container:" + loopback, "http://127.0.0.1:9090/metrics")
        ready = await_http(loopback, network, f"http://{loopback}:8025/readyz")
        remote = probe(network, f"http://{loopback}:9090/metrics")
        if local["status"] != 200 or not local["metrics"] or ready["status"] != 200 or remote["status"] != -1:
            raise RuntimeError("shared loopback metrics exposure did not match its boundary")
        print("PASS: shared separate metrics are reachable locally and not from another network namespace", flush=True)

        integrated = launch("integrated", True, "true")
        anonymous = await_http(integrated, network, f"http://{integrated}:8025/metrics")
        if anonymous["status"] != 401:
            raise RuntimeError("anonymous remote integrated metrics request was not denied")
        client = run(["docker", "run", "--rm", "-i", "--pull=never", "--label", owner_label, "--network", "container:" + integrated,
                      "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                      "--mount", f"type=bind,src={root / 'fixtures/prometheus-session-client.py'},dst=/client.py,readonly",
                      args.tools_image, "python3", "/client.py"], data=json.dumps({"password": password}), timeout=30)
        print(client.stdout.strip(), flush=True)

        standalone = launch("standalone", False, "0.0.0.0:9090")
        result = await_http(standalone, network, f"http://{standalone}:9090/metrics")
        if result["status"] != 200 or not result["metrics"]:
            raise RuntimeError("standalone wildcard metrics behavior changed")
        print("PASS: standalone wildcard metrics remain available", flush=True)
    finally:
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        interrupted, pending_signal = pending_signal, 0
        failures = []
        containers = run(["docker", "ps", "-aq", "--filter", "label=" + owner_label], check=False)
        if containers.returncode:
            failures.append("container inventory")
        for container in containers.stdout.splitlines():
            run(["docker", "rm", "-f", container], check=False)
        remaining = run(["docker", "ps", "-aq", "--filter", "label=" + owner_label], check=False)
        if remaining.returncode or remaining.stdout.strip():
            failures.append("container cleanup")
        networks = run(["docker", "network", "ls", "-q", "--filter", "label=" + owner_label], check=False)
        if networks.returncode:
            failures.append("network inventory")
        for network_id in networks.stdout.splitlines():
            run(["docker", "network", "rm", network_id], check=False)
        remaining = run(["docker", "network", "ls", "-q", "--filter", "label=" + owner_label], check=False)
        if remaining.returncode or remaining.stdout.strip():
            failures.append("network cleanup")
        if failures:
            raise RuntimeError("isolated metrics cleanup failed")
        if interrupted:
            raise SystemExit(128 + interrupted)
