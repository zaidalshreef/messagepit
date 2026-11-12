#!/usr/bin/env python3
"""Interrupt the synthetic metrics drill and verify its owned resources are removed."""
import argparse
import os
import re
import select
import signal
import subprocess
from pathlib import Path

root = Path(__file__).resolve().parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--image", required=True)
parser.add_argument("--tools-image", required=True)
args = parser.parse_args()


def output(command):
    return subprocess.check_output(command, text=True, timeout=15).splitlines()


def owned(label, kind):
    if kind == "container":
        return output(["docker", "ps", "-aq", "--filter", "label=" + label])
    return output(["docker", "network", "ls", "-q", "--filter", "label=" + label])


for signum in (signal.SIGTERM, signal.SIGINT):
    process = subprocess.Popen(
        ["python3", str(root / "verify-prometheus-boundary.py"), "--image", args.image, "--tools-image", args.tools_image],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, bufsize=1, start_new_session=True,
    )
    suffix = ""
    try:
        ready, _, _ = select.select([process.stdout], [], [], 30)
        line = process.stdout.readline().strip() if ready else ""
        match = re.fullmatch(r"PASS: shared wildcard metrics configuration fails at startup \(test ([0-9a-f]{16})\)", line)
        if not match:
            raise RuntimeError("drill did not reach the first checkpoint")
        suffix = match.group(1)
        label = "org.mim.devlab.metrics-test=" + suffix
        if not owned(label, "container") or not owned(label, "network"):
            raise RuntimeError("could not identify the drill's resources")
        if signum == signal.SIGINT:
            os.killpg(process.pid, signum)
        else:
            process.send_signal(signum)
        process.communicate(timeout=45)
        if process.returncode != 128 + signum:
            raise RuntimeError("drill returned an unexpected interruption status")
        if owned(label, "container") or owned(label, "network"):
            raise RuntimeError("interrupted drill retained owned resources")
        print(f"PASS: {signum.name} removed the drill's containers and network", flush=True)
    finally:
        if process.poll() is None:
            process.terminate()
            try:
                process.communicate(timeout=45)
            except subprocess.TimeoutExpired:
                process.kill()
                process.communicate()
        if suffix:
            label = "org.mim.devlab.metrics-test=" + suffix
            for container in owned(label, "container"):
                subprocess.run(["docker", "rm", "-f", container], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            for network in owned(label, "network"):
                subprocess.run(["docker", "network", "rm", network], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            if owned(label, "container") or owned(label, "network"):
                raise RuntimeError("test cleanup could not remove its owned resources")
