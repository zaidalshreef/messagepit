#!/usr/bin/env python3
"""Check that selected Go tests do not use the application's database setting."""

import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parent.parent
CASES = (
    ("server", "./server", "TestScopedHTMLCheckRespectsNetworkPolicy"),
    ("storage", "./internal/storage", "TestDeleteMessagesHandlesMissingAndDuplicateIDs"),
    ("pop3", "./internal/pop3", "TestPOP3"),
)
LOCAL_OVERRIDES = (
    "TestAIRechecksAccessBeforeSendingCapture",
    "TestWebhookBodyDownloadPreservesBytesAndScope",
    "TestScopedRecordReadsRecheckAccess",
    "TestScopedChannelReadsRecheckAccess",
    "TestLegacyThumbnailReturnsUsableImages",
    "TestExistingWebhookCredentialHeadersAreNotExposedInWorkspace",
    "TestCombinedSearchUsesOneSnapshot",
)


def main():
    failures = []
    with tempfile.TemporaryDirectory(prefix="devlab-test-db-isolation-") as directory:
        root = Path(directory)
        sentinel = root / "application.db"
        database = sqlite3.connect(sentinel)
        try:
            database.execute("CREATE TABLE synthetic_sentinel (value TEXT NOT NULL)")
            database.execute("INSERT INTO synthetic_sentinel VALUES ('do not modify')")
            database.commit()
        finally:
            database.close()
        original = sentinel.read_bytes()
        for name, package, test in CASES:
            for explicit in (False, True):
                sentinel.write_bytes(original)
                for suffix in ("-wal", "-shm"):
                    (root / (sentinel.name + suffix)).unlink(missing_ok=True)
                test_db = root / f"{name}-test.db"
                env = os.environ.copy()
                env["MP_DATABASE"] = str(sentinel)
                env.pop("MP_TEST_DATABASE", None)
                if explicit:
                    env["MP_TEST_DATABASE"] = str(test_db)
                result = subprocess.run(
                    ["go", "test", package, "-run", f"^{test}$", "-count=1", "-v"],
                    cwd=ROOT,
                    env=env,
                    text=True,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.STDOUT,
                    timeout=120,
                    check=False,
                )
                case = f"{name} {'explicit-test-db' if explicit else 'temporary-db'}"
                if result.returncode:
                    failures.append(f"{case}: selected Go test failed")
                    print(f"FAIL {case}\n{result.stdout[-1600:]}")
                elif f"--- PASS: {test} " not in result.stdout:
                    failures.append(f"{case}: selected Go test did not run")
                    print(f"FAIL {case}: selected Go test did not run")
                elif sentinel.read_bytes() != original or any(
                    (root / (sentinel.name + suffix)).exists() for suffix in ("-wal", "-shm")
                ):
                    failures.append(f"{case}: application database was changed")
                    print(f"FAIL {case}: application database was changed")
                elif explicit and not test_db.is_file():
                    failures.append(f"{case}: explicit test database was not used")
                    print(f"FAIL {case}: explicit test database was not used")
                else:
                    print(f"PASS {case}")
        sentinel.write_bytes(original)
        for suffix in ("-wal", "-shm"):
            (root / (sentinel.name + suffix)).unlink(missing_ok=True)
        env = os.environ.copy()
        env["MP_DATABASE"] = str(sentinel)
        env["MP_TEST_DATABASE"] = str(sentinel)
        result = subprocess.run(
            ["go", "test", "./server", "-run", "^(" + "|".join(LOCAL_OVERRIDES) + ")$", "-count=1", "-v"],
            cwd=ROOT,
            env=env,
            text=True,
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
            timeout=120,
            check=False,
        )
        if result.returncode:
            failures.append("server local overrides: selected Go tests failed")
            print(f"FAIL server local overrides\n{result.stdout[-1600:]}")
        elif any(f"--- PASS: {test} " not in result.stdout for test in LOCAL_OVERRIDES):
            failures.append("server local overrides: a selected Go test did not run")
            print("FAIL server local overrides: a selected Go test did not run")
        elif sentinel.read_bytes() != original or any(
            (root / (sentinel.name + suffix)).exists() for suffix in ("-wal", "-shm")
        ):
            failures.append("server local overrides: inherited test database was changed")
            print("FAIL server local overrides: inherited test database was changed")
        else:
            print("PASS server local overrides")
    if failures:
        raise SystemExit(f"FAIL: {len(failures)} isolation checks failed")
    print("PASS: application database setting was ignored in all selected checks")


if __name__ == "__main__":
    main()
