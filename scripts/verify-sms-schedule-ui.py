#!/usr/bin/env python3
"""Build and check the scheduled SMS indicator in a disposable source copy."""
import argparse
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

root = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("modules", type=Path, help="Existing node_modules matching this host")
args = parser.parse_args()
modules = args.modules.resolve(strict=True)
with tempfile.TemporaryDirectory(prefix="devlab-sms-ui-") as temporary:
    target = Path(temporary)
    (target / "server").mkdir()
    (target / "scripts" / "fixtures").mkdir(parents=True)
    shutil.copytree(root / "server" / "ui-src", target / "server" / "ui-src")
    for name in ("esbuild.config.mjs", "package.json"):
        shutil.copy2(root / name, target / name)
    for name in ("sms-schedule-status-check.cjs", "sms-queue-settings-check.cjs"):
        shutil.copy2(root / "scripts" / "fixtures" / name, target / "scripts" / "fixtures")
    if os.uname().sysname == "Darwin":
        subprocess.run(["cp", "-cR", str(modules), str(target / "node_modules")], check=True)
    else:
        shutil.copytree(modules, target / "node_modules", symlinks=True)
    subprocess.run(["node", "esbuild.config.mjs"], cwd=target, env=dict(os.environ, MINIFY="true"), check=True)
    subprocess.run(["node", "scripts/fixtures/sms-schedule-status-check.cjs"], cwd=target,
                   env=dict(os.environ, DEVLAB_SMS_SCHEDULE_UI_FIXTURE="1"), check=True)
    subprocess.run(["node", "scripts/fixtures/sms-queue-settings-check.cjs"], cwd=target,
                   env=dict(os.environ, DEVLAB_SMS_SCHEDULE_UI_FIXTURE="1"), check=True)
