#!/usr/bin/env python3
"""Check build-context filtering using a synthetic, disposable checkout."""

import argparse
import hashlib
import io
import json
from pathlib import Path
import secrets
import shlex
import signal
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parent.parent
pending_signal = 0
EXCLUDED = (
    "internal/storage/context-canary.go/credential.dat",
    "server/ui-src/components/context-canary.vue/credential.dat",
    "server/ui-src/assets/context-canary.scss/credential.dat",
    ".env",
    ".git/config",
    "internal/storage/backup.sqlite",
    "internal/storage/testdata/context-canary.go",
    "server/ui/api/v1/context-canary.key",
    "server/ui/context-canary.png",
    "server/ui/context-canary.go",
    "server/ui/context-canary.js",
    "server/ui/context-canary.woff2",
    "server/ui/dist/context-canary.js",
    "server/ui-src/.env.synthetic.js",
    "server/ui-src/.git/context-canary.js",
    "server/ui-src/node_modules/context-canary.js",
    "docs/context-canary.txt",
)
REQUIRED = (
    "main.go",
    "go.mod",
    "go.sum",
    "package.json",
    "package-lock.json",
    "esbuild.config.mjs",
    "cmd/root.go",
    "config/config.go",
    "internal/htmlcheck/caniemail-data.json",
    "internal/storage/schemas/1.0.0.sql",
    "sendmail/cmd/cmd.go",
    "server/apiv1/environments.go",
    "server/ui/api/v1/index.html",
    "server/ui/api/v1/swagger.json",
    "server/ui/mim-logo.png",
    "server/ui/service-worker.js",
    "server/ui/theme.js",
    "server/ui/auth-language.js",
    "server/ui/devlab-font-regular.woff2",
    "server/ui/devlab-font-semibold.woff2",
    "server/ui/devlab-arabic-regular.woff2",
    "server/ui/devlab-arabic-semibold.woff2",
    "server/ui/IBM-Plex-LICENSE.txt",
    "server/ui/IBM-Plex-Arabic-LICENSE.txt",
    "server/ui-src/app.js",
    "server/ui-src/assets/styles.scss",
    "server/ui-src/components/AppLayout.vue",
)


def check(command, **kwargs):
    return subprocess.run(command, check=True, capture_output=True, timeout=120, **kwargs)


def docker_probe(context, base_image):
    base = subprocess.run(["docker", "image", "inspect", base_image, "--format", "{{.Id}}"], text=True, capture_output=True, timeout=30)
    if base.returncode:
        raise RuntimeError("Cannot inspect the local base image; check Docker and the image name")
    excluded = " ".join(shlex.quote(name) for name in EXCLUDED)
    required = " ".join(shlex.quote(name) for name in REQUIRED)
    dockerfile = f"""ARG PROBE_BASE=alpine:3.23.3
FROM ${{PROBE_BASE}}
WORKDIR /context
COPY . .
RUN failed=0; \\
    for path in {excluded}; do if [ -e "$path" ]; then echo "EXPOSED:$path"; failed=1; fi; done; \\
    for path in {required}; do if [ ! -f "$path" ]; then echo "MISSING:$path"; failed=1; fi; done; \\
    exit "$failed"
"""
    result = subprocess.run(
        ["docker", "build", "--pull=false", "--no-cache", "--network=none", "--progress=plain",
         "--output=type=cacheonly", "--build-arg", "PROBE_BASE=" + base_image, "-f", "-", str(context)],
        input=dockerfile, text=True, capture_output=True, timeout=120,
    )
    if result.returncode:
        print((result.stdout + result.stderr).strip())
        raise RuntimeError("Docker context check failed")
    return {"base_image_id": base.stdout.strip()}


def podman_probe(context):
    suffix = secrets.token_hex(8)
    tag = "localhost/mim-devlab-context-check:" + suffix
    label = "org.mim.devlab.context-check"
    exists = subprocess.run(["podman", "image", "exists", tag], capture_output=True, timeout=30)
    if exists.returncode != 1:
        raise RuntimeError("Podman is unavailable or the test image tag is already in use")
    print(json.dumps({"event": "podman-test-start", "test_id": suffix}), flush=True)
    try:
        check(["podman", "build", "--pull=never", "--network=none", "--format=docker", "--label", label + "=" + suffix,
               "-t", tag, "-f", "-", str(context)], input=b"FROM scratch\nCOPY . /context/\n")
        image = context.parent / "context-test.tar"
        check(["podman", "save", "--format", "docker-archive", "-o", str(image), tag])
        with tarfile.open(image) as outer:
            manifest = json.load(outer.extractfile("manifest.json"))
            if len(manifest) != 1:
                raise RuntimeError("Unexpected Podman image archive")
            names = set()
            for layer in manifest[0]["Layers"]:
                with tarfile.open(fileobj=io.BytesIO(outer.extractfile(layer).read())) as inner:
                    names.update(item.name.lstrip("./") for item in inner.getmembers() if item.isfile())
        exposed = [name for name in EXCLUDED if "context/" + name in names]
        missing = [name for name in REQUIRED if "context/" + name not in names]
        if exposed or missing:
            raise RuntimeError(f"Podman context check failed: exposed={exposed}, missing={missing}")
    finally:
        signal.signal(signal.SIGINT, record_interrupt)
        signal.signal(signal.SIGTERM, record_interrupt)
        exists = subprocess.run(["podman", "image", "exists", tag], capture_output=True, timeout=30)
        if exists.returncode == 0:
            info = json.loads(check(["podman", "image", "inspect", tag], text=True).stdout)[0]
            labels = info.get("Labels") or info.get("Config", {}).get("Labels") or {}
            if labels.get(label) != suffix:
                raise RuntimeError("Refusing to remove a test image with an unexpected label")
            check(["podman", "image", "rm", tag])
            exists = subprocess.run(["podman", "image", "exists", tag], capture_output=True, timeout=30)
        if exists.returncode != 1:
            raise RuntimeError("Could not verify Podman test-image cleanup")
        signal.signal(signal.SIGINT, interrupt)
        signal.signal(signal.SIGTERM, interrupt)
        if pending_signal:
            raise SystemExit(128 + pending_signal)
    return {"cleanup": "PASS"}


def interrupt(signum, _frame):
    record_interrupt(signum, _frame)
    raise SystemExit(128 + signum)


def record_interrupt(signum, _frame):
    global pending_signal
    pending_signal = signum


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--engine", choices=("docker", "podman"), default="docker")
    parser.add_argument("--base-image", help="Locally available Docker image with /bin/sh")
    args = parser.parse_args()
    if args.engine == "docker" and not args.base_image:
        parser.error("--base-image is required for Docker")
    signal.signal(signal.SIGINT, interrupt)
    signal.signal(signal.SIGTERM, interrupt)

    commit = check(["git", "-C", str(ROOT), "rev-parse", "HEAD"], text=True).stdout.strip()
    archive = check(["git", "-C", str(ROOT), "archive", "HEAD"]).stdout
    ignore = (ROOT / ".dockerignore").read_bytes()
    with tempfile.TemporaryDirectory(prefix="mim-devlab-context-check-") as directory:
        context = Path(directory) / "context"
        context.mkdir()
        check(["tar", "-xf", "-", "-C", str(context)], input=archive)
        (context / ".dockerignore").write_bytes(ignore)
        for name in EXCLUDED:
            path = context / name
            if path.exists():
                raise RuntimeError(f"Synthetic fixture already exists in archive: {name}")
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("synthetic fixture\n")
        details = docker_probe(context, args.base_image) if args.engine == "docker" else podman_probe(context)

    print(json.dumps({
        "status": "PASS",
        "engine": args.engine,
        "source": "git archive HEAD with working-tree .dockerignore",
        "source_head": commit,
        "dockerignore_sha256": hashlib.sha256(ignore).hexdigest(),
        "excluded_fixtures": len(EXCLUDED),
        "required_fixtures": len(REQUIRED),
        **details,
    }))


if __name__ == "__main__":
    try:
        main()
    except subprocess.CalledProcessError as error:
        detail = error.stderr.decode(errors="replace") if isinstance(error.stderr, bytes) else error.stderr or ""
        lines = detail.strip().splitlines()
        raise SystemExit("Build-context check failed: " + (lines[-1] if lines else str(error))) from None
    except (OSError, RuntimeError, subprocess.TimeoutExpired) as error:
        raise SystemExit("Build-context check failed: " + str(error)) from None
