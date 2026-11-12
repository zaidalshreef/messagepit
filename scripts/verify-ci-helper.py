#!/usr/bin/env python3
"""Exercise the CI helper image against an isolated synthetic MIM DevLab."""

import argparse
import hashlib
import json
from pathlib import Path
import secrets
import signal
import subprocess
import tempfile
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parent.parent
FIXTURE = ROOT / "scripts/fixtures/ci-helper-client.py"
pending = 0


def interrupt(signum, _frame):
    global pending
    pending = signum
    raise SystemExit(128 + signum)


def run(command, **kwargs):
    return subprocess.run(command, capture_output=True, text=True, timeout=90, **kwargs)


def require(command, **kwargs):
    result = run(command, **kwargs)
    if result.returncode:
        raise RuntimeError("synthetic container operation failed")
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--engine", choices=("docker", "podman"), default="docker")
    parser.add_argument("--helper-platform", choices=("linux/amd64", "linux/arm64"))
    parser.add_argument("--app-image", required=True)
    parser.add_argument("--helper-image", required=True)
    parser.add_argument("--tools-image", required=True)
    args = parser.parse_args()
    engine = args.engine
    helper_platform = ["--platform", args.helper_platform] if args.helper_platform else []
    signal.signal(signal.SIGINT, interrupt)
    signal.signal(signal.SIGTERM, interrupt)
    suffix = secrets.token_hex(8)
    label = "org.mim.devlab.ci-helper=" + suffix
    app = "mim-devlab-ci-app-" + suffix
    proxy = "mim-devlab-ci-tls-" + suffix
    volume = "mim-devlab-ci-reports-" + suffix
    result = {"status": "FAIL", "engine": engine}
    state = None

    with tempfile.TemporaryDirectory(prefix="mim-devlab-ci-helper-", dir=ROOT.parent) as directory:
        root = Path(directory)
        password = secrets.token_urlsafe(24)
        try:
            helper = run([engine, "image", "inspect", args.helper_image, "--format", "{{json .Config}}"])
            if helper.returncode:
                raise RuntimeError("CI helper image is not available locally")
            config = json.loads(helper.stdout)
            if config.get("User") != "65532:65532" or config.get("Entrypoint"):
                raise RuntimeError("CI helper image user or entrypoint is unsuitable")
            result["helper_image_id"] = require([engine, "image", "inspect", args.helper_image, "--format", "{{.Id}}"]).stdout.strip()
            result["app_image_id"] = require([engine, "image", "inspect", args.app_image, "--format", "{{.Id}}"]).stdout.strip()
            # The runner launches a shell and supplies the job script on stdin.
            probe = require([engine, "run", "--rm", "-i", "--pull=never", *helper_platform, "--label", label, "--network", "none",
                             "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                             "--tmpfs", "/tmp:rw,noexec,nosuid,size=8m,mode=1777", args.helper_image, "sh"],
                            input="set -eu\ntest \"$(id -u)\" = 65532\ntest ! -w /usr/local/bin/mim-devlab-assert-captures\ntouch /tmp/ci-helper-probe\ncommand -v bash curl jq grep >/dev/null\nsha256sum /usr/local/bin/mim-devlab-assert-captures\nuname -m\n")
            expected_hash = hashlib.sha256((ROOT / "scripts/assert-captures.sh").read_bytes()).hexdigest()
            lines = probe.stdout.splitlines()
            if len(lines) != 2 or not lines[0].split() or lines[0].split()[0] != expected_hash:
                raise RuntimeError("helper image contains a different assertion script")
            machine = lines[1].strip()
            if args.helper_platform and machine != {"linux/amd64": "x86_64", "linux/arm64": "aarch64"}[args.helper_platform]:
                raise RuntimeError("helper ran on an unexpected architecture")
            result["helper_script_sha256"] = expected_hash
            result["helper_machine"] = machine
            existing = run([engine, "volume", "inspect", volume])
            if existing.returncode == 0:
                raise RuntimeError("synthetic volume name already exists")
            require([engine, "volume", "create", "--label", label, volume])
            require([engine, "run", "--rm", "--pull=never", *helper_platform, "--user", "0:0", "--label", label, "--network", "none",
                     "--mount", "type=volume,src=" + volume + ",dst=/reports", args.helper_image, "chown", "65532:65532", "/reports"])
            app_env = root / "app.env"
            app_env.write_text("\n".join([
                "MP_LOCAL_AUTH=1", "MP_LOCAL_ADMIN_PASSWORD=" + password, "MP_LOCAL_PUBLIC_URL=http://127.0.0.1:8025",
                "MP_DATABASE=/tmp/devlab.db", "MP_UI_BIND_ADDR=127.0.0.1:8025", "MP_SMTP_BIND_ADDR=127.0.0.1:1025",
                "MP_TWILIO_BIND_ADDR=127.0.0.1:8200", "MP_WEBHOOK_BIND_ADDR=127.0.0.1:8300",
                "MP_SMTP_AUTH_ALLOW_INSECURE=1", "MP_DISABLE_VERSION_CHECK=1",
            ]) + "\n")
            app_env.chmod(0o600)
            require([engine, "run", "-d", "--pull=never", "--name", app, "--label", label,
                     "--network", "none", "--read-only", "--user", "65532:65532", "--tmpfs", "/tmp:rw,noexec,nosuid,size=32m,mode=1777",
                     "--env-file", str(app_env), args.app_image, "--sendgrid", "", "--oursms", ""])
            network = require([engine, "inspect", app, "--format", "{{.HostConfig.NetworkMode}}"])
            if network.stdout.strip() != "none":
                raise RuntimeError("application network isolation was not confirmed")
            mount_fixture = "type=bind,src=" + str(FIXTURE) + ",dst=/fixture.py,readonly"
            fixture_base = [engine, "run", "--rm", "-i", "--pull=never", "--label", label, "--network", "container:" + app,
                            "--read-only", "--user", "65532:65532", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                            "--tmpfs", "/tmp:rw,noexec,nosuid,size=8m,mode=1777", "--mount", mount_fixture, args.tools_image,
                            "python3", "/fixture.py"]
            state = json.loads(require(fixture_base + ["setup"], input=json.dumps({"password": password})).stdout)

            certificate, key = root / "server.crt", root / "server.key"
            require(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1", "-subj", "/CN=127.0.0.1",
                     "-addext", "subjectAltName=IP:127.0.0.1", "-keyout", str(key), "-out", str(certificate)])
            # This key belongs only to the disposable synthetic certificate.
            certificate.chmod(0o644)
            key.chmod(0o644)
            require([engine, "run", "-d", "--pull=never", "--name", proxy, "--label", label, "--network", "container:" + app,
                     "--read-only", "--user", "65532:65532", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                     "--mount", mount_fixture,
                     "--mount", "type=bind,src=" + str(certificate) + ",dst=/certs/server.crt,readonly",
                     "--mount", "type=bind,src=" + str(key) + ",dst=/certs/server.key,readonly",
                     args.tools_image, "python3", "/fixture.py", "proxy"])
            require(fixture_base[:-2] + ["python3", "-c", "import socket,time\nfor _ in range(100):\n try:\n  socket.create_connection(('127.0.0.1',9443),timeout=1).close(); break\n except OSError: time.sleep(.1)\nelse: raise SystemExit(1)"])

            sensitive = [password, state["tokens"][0]["secret"], state["tokens"][1]["secret"], *state["environments"],
                         "ci-helper-synthetic", "Synthetic private", "012345", "654321", "recipient@example.test"]
            cases = (
                ("success", True, state["environments"][0], {"MESSAGEPIT_EXPECT_EMAIL_BODY": "OTP 012345", "MESSAGEPIT_EXPECT_SMS": "1", "MESSAGEPIT_EXPECT_WEBHOOKS": "1"}, "pass"),
                ("forbidden", True, state["environments"][0], {"MESSAGEPIT_EXPECT_EMAILS": "0", "MESSAGEPIT_EXPECT_NO_SMS": "1"}, "failure"),
                ("other-environment", True, state["environments"][1], {}, "error"),
                ("untrusted-tls", False, state["environments"][0], {}, "error"),
            )
            for name, trust, environment, extra, wanted in cases:
                env = {"MESSAGEPIT_URL": "https://127.0.0.1:9443", "MESSAGEPIT_ENVIRONMENT_ID": environment,
                       "MESSAGEPIT_CORRELATION_ID": "ci-helper-synthetic", "MESSAGEPIT_TOKEN": state["tokens"][0]["secret"],
                       "MESSAGEPIT_WAIT_SECONDS": "0", "MESSAGEPIT_JUNIT_REPORT": "/reports/" + name + ".xml", "MESSAGEPIT_JUNIT_NAME": name}
                if trust:
                    env["CURL_CA_BUNDLE"] = "/certs/server.crt"
                env.update(extra)
                envfile = root / (name + ".env")
                envfile.write_text("".join(key + "=" + value + "\n" for key, value in env.items()))
                envfile.chmod(0o600)
                job = run([engine, "run", "--rm", "-i", "--pull=never", *helper_platform, "--label", label, "--network", "container:" + app,
                           "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--tmpfs", "/tmp:rw,noexec,nosuid,size=8m,mode=1777",
                           "--mount", "type=volume,src=" + volume + ",dst=/reports",
                           "--mount", "type=bind,src=" + str(certificate) + ",dst=/certs/server.crt,readonly", "--env-file", str(envfile),
                           args.helper_image, "sh"], input="set -eu\nmim-devlab-assert-captures\n")
                if (job.returncode == 0) != (wanted == "pass"):
                    raise RuntimeError("CI helper returned an unexpected status")
                if name == "untrusted-tls" and "curl: (60)" not in job.stderr:
                    raise RuntimeError("untrusted TLS failed for a reason other than certificate verification")
                if name == "forbidden" and "Unexpected captures in forbidden channels: sms" not in job.stderr:
                    raise RuntimeError("forbidden SMS was not the cause of failure")
                if name == "other-environment" and "Unable to query the MessagePit environment" not in job.stderr:
                    raise RuntimeError("cross-environment request did not fail at the scoped API")
                if any(value in job.stdout + job.stderr for value in sensitive):
                    raise RuntimeError("CI helper output disclosed synthetic data")
                report = require([engine, "run", "--rm", "--pull=never", *helper_platform, "--label", label, "--network", "none",
                                  "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
                                  "--mount", "type=volume,src=" + volume + ",dst=/reports,readonly", args.helper_image,
                                  "sh", "-c", "stat -c %a /reports/" + name + ".xml && cat /reports/" + name + ".xml"])
                mode, xml = report.stdout.split("\n", 1)
                suite = ET.fromstring(xml).find("testsuite")
                case = suite.find("testcase") if suite is not None else None
                if mode != "600" or case is None or case.get("name") != name or (case.find("failure") is not None) != (wanted == "failure") or (case.find("error") is not None) != (wanted == "error"):
                    raise RuntimeError("CI helper produced an unexpected report")
                if any(value in xml for value in sensitive):
                    raise RuntimeError("CI report disclosed synthetic data")
            result.update(shell="PASS", scoped_three_channel="PASS", forbidden="PASS", cross_environment="PASS", verified_tls="PASS", untrusted_tls="PASS", redaction="PASS")
            cleaned = json.loads(require(fixture_base + ["cleanup"], input=json.dumps({"password": password, **state})).stdout)
            if cleaned.get("cleanup") != "PASS":
                raise RuntimeError("synthetic records or credentials remain")
            result["capture_cleanup"] = "PASS"
            result["status"] = "PASS"
        except (OSError, RuntimeError, ValueError, subprocess.TimeoutExpired, ET.ParseError) as error:
            result["reason"] = str(error)
        finally:
            signal.signal(signal.SIGINT, signal.SIG_IGN)
            signal.signal(signal.SIGTERM, signal.SIG_IGN)
            containers = run([engine, "ps", "-aq", "--filter", "label=" + label])
            owned = []
            for container in containers.stdout.splitlines():
                inspected = run([engine, "inspect", container, "--format", "{{.Name}}"])
                if inspected.returncode == 0:
                    owned.append((container, inspected.stdout.strip().lstrip("/")))
            # Podman can retain a namespace owner while another container uses it.
            for container, _ in sorted(owned, key=lambda item: item[1] == app):
                run([engine, "rm", "-f", container])
            remaining = run([engine, "ps", "-aq", "--filter", "label=" + label])
            volumes = run([engine, "volume", "ls", "-q", "--filter", "label=" + label])
            for owned in volumes.stdout.splitlines():
                run([engine, "volume", "rm", owned])
            remaining_volumes = run([engine, "volume", "ls", "-q", "--filter", "label=" + label])
            clean = (all(item.returncode == 0 for item in (containers, remaining, volumes, remaining_volumes))
                     and not remaining.stdout.strip() and not remaining_volumes.stdout.strip())
            result["container_cleanup"] = "PASS" if clean else "FAIL"
            if not clean:
                result["status"] = "FAIL"
            print(json.dumps(result), flush=True)
    if pending:
        raise SystemExit(128 + pending)
    if result["status"] != "PASS":
        raise SystemExit(1)


if __name__ == "__main__":
    main()
