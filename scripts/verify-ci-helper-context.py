#!/usr/bin/env python3
"""Verify the CI-helper build context with disposable synthetic files."""

import argparse
import hashlib
import io
import json
from pathlib import Path
import secrets
import signal
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent.parent
CANARIES = (
    ".env",
    ".git/config",
    "README.md",
    "scripts/private.env",
    "scripts/assert-captures.sh.pem",
    "scripts/fixtures/private.txt",
    "internal/storage/private.db",
    "node_modules/private.key",
    "server/ui/dist/private.js",
)
pending = 0


def interrupt(signum, _frame):
    global pending
    pending = signum
    raise SystemExit(128 + signum)


def run(command, **kwargs):
    return subprocess.run(command, capture_output=True, text=True, timeout=120, **kwargs)


def require(command, **kwargs):
    result = run(command, **kwargs)
    if result.returncode:
        raise RuntimeError("container build or inspection failed")
    return result


def image_present(engine, image):
    command = [engine, "image", "exists", image] if engine == "podman" else [engine, "image", "inspect", image]
    inspected = run(command)
    if inspected.returncode == 0:
        return True
    if engine == "podman" and inspected.returncode == 1:
        return False
    if engine == "docker" and run([engine, "info", "--format", "{{.ID}}"]).returncode == 0:
        return False
    raise RuntimeError("cannot verify image inventory")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--engine", choices=("docker", "podman"), default="docker")
    parser.add_argument("--ignore-file", type=Path, default=ROOT / "Dockerfile.ci-helper.dockerignore")
    parser.add_argument("--directory-canary", action="store_true", help="Replace the expected file with a synthetic directory")
    args = parser.parse_args()
    signal.signal(signal.SIGINT, interrupt)
    signal.signal(signal.SIGTERM, interrupt)
    ignore = args.ignore_file.read_bytes()
    suffix = secrets.token_hex(8)
    label_key = "org.mim.devlab.ci-context"
    image = "localhost/mim-devlab-ci-context:" + suffix
    result = {"status": "FAIL", "engine": args.engine}

    with tempfile.TemporaryDirectory(prefix="mim-devlab-ci-context-") as directory:
        root = Path(directory)
        (root / "scripts").mkdir()
        (root / "scripts/assert-captures.sh").write_bytes((ROOT / "scripts/assert-captures.sh").read_bytes())
        for name in CANARIES:
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("synthetic context canary\n")
        if args.directory_canary:
            script = root / "scripts/assert-captures.sh"
            script.unlink()
            script.mkdir()
            (script / "private.key").write_text("synthetic directory canary\n")
        # An empty generic ignore makes Docker's file-specific precedence visible.
        (root / ".dockerignore").write_text("")
        probe = root / "Probe.Dockerfile"
        probe.write_text("FROM scratch\nCOPY . /context/\n")
        specific = root / "Probe.Dockerfile.dockerignore"
        specific.write_bytes(ignore)
        try:
            if image_present(args.engine, image):
                raise RuntimeError("synthetic image tag already exists")
            command = [args.engine, "build", "--pull=never" if args.engine == "podman" else "--pull=false",
                       "--network=none", "--no-cache", "--label", label_key + "=" + suffix, "-t", image, "-f", str(probe)]
            if args.engine == "podman":
                command.extend(["--format=docker", "--ignorefile", str(specific)])
            command.append(str(root))
            require(command)
            archive = root / "probe-image.tar"
            save = [args.engine, "save"]
            if args.engine == "podman":
                save.extend(["--format", "docker-archive"])
            require(save + ["-o", str(archive), image])
            names = set()
            with tarfile.open(archive) as outer:
                manifest = json.load(outer.extractfile("manifest.json"))
                if len(manifest) != 1:
                    raise RuntimeError("unexpected image archive")
                for layer in manifest[0]["Layers"]:
                    with tarfile.open(fileobj=io.BytesIO(outer.extractfile(layer).read())) as inner:
                        names.update(item.name.lstrip("./") for item in inner.getmembers() if item.isfile())
            exposed = [name for name in CANARIES if "context/" + name in names]
            missing = "context/scripts/assert-captures.sh" not in names
            directory_exposed = "context/scripts/assert-captures.sh/private.key" in names
            if missing != args.directory_canary or exposed or directory_exposed:
                raise RuntimeError(f"context allowlist mismatch: helper_missing={missing}, exposed={exposed}, directory_exposed={directory_exposed}")
            result.update(status="PASS", ignored_fixtures=len(CANARIES), required_files=0 if args.directory_canary else 1,
                          directory_canary=args.directory_canary,
                          ignore_sha256=hashlib.sha256(ignore).hexdigest())
        except (OSError, RuntimeError, ValueError, subprocess.TimeoutExpired, tarfile.TarError) as error:
            result["reason"] = str(error)
        finally:
            signal.signal(signal.SIGINT, signal.SIG_IGN)
            signal.signal(signal.SIGTERM, signal.SIG_IGN)
            try:
                if image_present(args.engine, image):
                    inspected = require([args.engine, "image", "inspect", image, "--format", "{{json .Config.Labels}}"])
                    labels = json.loads(inspected.stdout) or {}
                    if labels.get(label_key) != suffix:
                        result["cleanup"] = "REFUSED: unexpected label"
                    else:
                        removed = run([args.engine, "image", "rm", image])
                        result["cleanup"] = "PASS" if removed.returncode == 0 and not image_present(args.engine, image) else "FAIL"
                else:
                    result["cleanup"] = "PASS"
            except (OSError, RuntimeError, ValueError, subprocess.TimeoutExpired):
                result["cleanup"] = "FAIL"
            if result["cleanup"] != "PASS":
                result["status"] = "FAIL"
            print(json.dumps(result), flush=True)
    if pending:
        raise SystemExit(128 + pending)
    if result["status"] != "PASS":
        raise SystemExit(1)


if __name__ == "__main__":
    main()
