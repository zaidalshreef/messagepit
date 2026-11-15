#!/usr/bin/env python3
"""Walk the guide in disposable workspaces with an owned loopback proxy."""

import argparse
import importlib.util
import json
import os
import pathlib
import select
import signal
import socket
import subprocess
import sys
import tempfile
import threading

root = pathlib.Path(__file__).resolve().parents[1]
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--binary", type=pathlib.Path, required=True, help="native DevLab executable")
parser.add_argument("--playwright-cli", type=pathlib.Path, required=True, help="Playwright CLI wrapper")
args = parser.parse_args()
binary = args.binary.resolve(strict=True)
cli = str(args.playwright_cli.resolve(strict=True))
spec = importlib.util.spec_from_file_location("matrix", root / "scripts/verify-mailpit-matrix.py")
matrix = importlib.util.module_from_spec(spec)
spec.loader.exec_module(matrix)
template = (root / "scripts/fixtures/connection-guide-no-screenshots.browser.js").read_text()


class Gateway:
    def __init__(self):
        self.listener = socket.socket()
        self.listener.bind(("127.0.0.1", 0))
        self.listener.listen(30)
        self.listener.settimeout(0.2)
        self.port = self.listener.getsockname()[1]
        self.stopped = threading.Event()
        self.process = None
        self.backend = None
        self.thread = None

    def start(self, process, backend):
        self.process, self.backend = process, backend
        self.thread = threading.Thread(target=self.serve, daemon=True)
        self.thread.start()

    def serve(self):
        while not self.stopped.is_set():
            try:
                client, _ = self.listener.accept()
            except socket.timeout:
                continue
            except OSError:
                break
            threading.Thread(target=self.relay, args=(client,), daemon=True).start()

    def relay(self, client):
        upstream = None
        try:
            upstream = matrix.verified_connection(self.process, self.backend)
            client.setblocking(False)
            upstream.setblocking(False)
            peers = {client: upstream, upstream: client}
            while not self.stopped.is_set():
                readable, _, errors = select.select(list(peers), [], list(peers), 0.2)
                if errors:
                    break
                for source in readable:
                    data = source.recv(65536)
                    if not data:
                        return
                    target = peers[source]
                    target.setblocking(True)
                    target.sendall(data)
                    target.setblocking(False)
        except (OSError, RuntimeError):
            pass
        finally:
            client.close()
            if upstream is not None:
                upstream.close()

    def close(self):
        self.stopped.set()
        self.listener.close()
        if self.thread:
            self.thread.join(timeout=3)


def command(args, env, cwd, label):
    result = subprocess.run(args, env=env, cwd=cwd, text=True, capture_output=True, timeout=90)
    if result.returncode:
        raise RuntimeError(label + " failed: " + (result.stderr + result.stdout)[-2500:])
    return result.stdout


def run_mode(mode, directory):
    gateway = Gateway()
    http_port, smtp_port = matrix.reserve_ports(2)
    origin = "http://127.0.0.1:" + str(gateway.port)
    env = {
        "PATH": os.environ.get("PATH", "/usr/bin:/bin:/usr/sbin:/sbin"),
        "HOME": str(directory),
        "TMPDIR": str(directory),
        "MP_DATABASE": str(directory / (mode + ".db")),
        "MP_DISABLE_VERSION_CHECK": "1",
        "MP_LOCAL_PUBLIC_URL": origin,
        "MP_ALLOW_INSECURE_HTTP": "1",
    }
    if mode == "open":
        env["MP_OPEN_WORKSPACE"] = "1"
    else:
        env["MP_LOCAL_AUTH"] = "1"
        env["MP_LOCAL_ADMIN_PASSWORD"] = "synthetic-m62-admin-password"
    args = [
        str(binary), "--listen", "127.0.0.1:" + str(http_port),
        "--smtp", "127.0.0.1:" + str(smtp_port), "--sendgrid=", "--oursms=",
        "--twilio=", "--webhook=", "--pop3=", "--disable-version-check", "--smtp-disable-rdns",
    ]
    log_path = directory / (mode + "-server.log")
    browser_env = env.copy()
    browser_env["NPM_CONFIG_CACHE"] = str(pathlib.Path.home() / ".npm")
    browser_env["NPM_CONFIG_OFFLINE"] = "true"
    browser_env["PWTEST_SOCKETS_DIR"] = str(directory)
    session = "m62-" + mode + "-" + str(os.getpid())
    browser_open = False
    try:
        with log_path.open("wb") as log:
            process = subprocess.Popen(args, env=env, cwd=directory, stdout=log, stderr=subprocess.STDOUT)
            try:
                matrix.wait_for_owned_listeners(process, (http_port, smtp_port))
                gateway.start(process, http_port)
                fixture = directory / (mode + ".browser.js")
                code = template.replace("__M62_MODE__", mode).replace("__M62_ORIGIN__", origin)
                fixture.write_text(code.rstrip().removesuffix(";") + "\n")
                browser_open = True
                command([cli, "-s=" + session, "open", origin, "--browser=chrome"], browser_env, directory, mode + "-open")
                result = command([cli, "-s=" + session, "run-code", "--filename", str(fixture)], browser_env, directory, mode + "-run")
                try:
                    outcome = json.loads(result.split("### Result\n", 1)[1].splitlines()[0])
                except (IndexError, json.JSONDecodeError) as exc:
                    raise RuntimeError(mode + " returned no browser result") from exc
                expected_mode = "open" if mode == "open" else "local-account"
                if outcome.get("result") != "PASS" or outcome.get("mode") != expected_mode:
                    raise RuntimeError(mode + " did not return PASS")
                print(json.dumps(outcome, ensure_ascii=False), flush=True)
            finally:
                if browser_open:
                    try:
                        command([cli, "-s=" + session, "close"], browser_env, directory, mode + "-close")
                    except Exception as exc:
                        print(mode + " browser cleanup: " + str(exc), file=sys.stderr, flush=True)
                gateway.close()
                if process.poll() is None:
                    process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait(timeout=5)
    except Exception:
        gateway.close()
        raise


def interrupt(_signal, _frame):
    raise KeyboardInterrupt


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, interrupt)
    try:
        with tempfile.TemporaryDirectory(prefix="m62-guide-", dir="/tmp") as tmp:
            for mode in ("open", "local"):
                run_mode(mode, pathlib.Path(tmp))
    except KeyboardInterrupt:
        raise SystemExit("Interrupted; temporary fixture processes were stopped")
