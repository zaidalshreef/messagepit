#!/usr/bin/env python3
"""Run email capture and deletion tests against an isolated local rqlite node."""
import argparse
import json
from pathlib import Path
import secrets
import signal
import subprocess

ROOT = Path(__file__).resolve().parent.parent
RQLITE = "rqlite/rqlite@sha256:f9a1d17e4e0589c9ed9eee88f9cacb8eb45dc645bcd12051d00b1e6111035226"
TESTS = [
    "TestDeleteMessagesHandlesMissingAndDuplicateIDs",
    "TestDeleteMessagesRollsBackAndReleasesDatabaseOnFailure",
    "TestDeleteMessagesRejectsMalformedSizeWithoutPartialDeletion",
    "TestDeleteMessagesWithNoMatchesDoesNotPruneTags",
    "TestConcurrentBulkDeletesCountEachEmailOnce",
    "TestDeleteAllRollsBackAndReleasesDatabaseOnFailure",
    "TestDeleteAllRollsBackEveryTableOnFailure",
    "TestConcurrentDeleteAllCountsEachEmailOnce",
    "TestSelectedDeleteRollsBackOnTagCleanupFailure",
    "TestSelectedDeleteRejectsMalformedTagWithoutDeleting",
    "TestSelectedDeleteRollsBackWhenCleanupBecomesInvalid",
    "TestSelectedDeleteRollsBackWhenMailboxTriggerInvalidatesCleanup",
    "TestStoreRollsBackSummaryOnDataFailure",
    "TestStandaloneEmailMIMEPartLimit",
    "TestScopedStoreRejectsMissingEnvironmentWithoutPartialCapture",
    "TestRqliteBlindRecipientCaptureAndRecovery",
    "TestRqliteTagScopeMigrationAndRecovery",
    "TestRqliteLiteralTagMigrationAndRecovery",
    "TestRqliteApplicationTagCaptureAndRecovery",
    "TestPostmarkRqliteApplicationTags",
    "TestRqliteMailgunApplicationTags",
    "TestRqliteSendGridCategories",
    "TestRqliteScheduledJSONAtomicityAndRecovery",
    "TestRqliteSMTPApplicationMetadata",
    "TestRqliteScheduledEmailLifecycle",
    "TestRqliteSMTPScheduledCaptureAndDeduplication",
    "TestRqliteScheduledUniqueCancellation",
    "TestRqliteSMTPTimedTransactions",
    "TestRqliteSMTPAPISubstitutionRecovery",
    "TestRqliteSMTPRecipientVariablesRecovery",
    "TestRqliteSMTPRecipientContainerRecovery",
    "TestRqliteSMSDirectionMigrationAndRecovery",
    "TestLiteralTagSearchAndBulkActions",
    "TestStandaloneListsAndSearchRejectUnreadableRows",
    "TestAutomaticPruneRollsBackOnDeleteFailure",
    "TestAutomaticPruneRollsBackOnTagCleanupFailure",
    "TestAutomaticPruneCountsOverlappingAgeAndSizeLimitsOnce",
    "TestAutomaticPruneHonorsAgeWithoutCountLimit",
    "TestAutomaticPruneRejectsMalformedSizeWithoutDeletion",
    "TestAutomaticPruneWithNoCandidatesPreservesUnusedTags",
    "TestAutomaticPruneHonorsDemoOffset",
    "TestConcurrentAutomaticPrunesPreserveLimit",
    "TestAutomaticPruneBatchesLargeMailbox",
    "TestAutomaticPruneBoundsCombinedPolicies",
    "TestRqliteAutomaticPruneDoesNotUseStaleSelection",
]
SUBTESTS = [
    "TestRqliteMailgunApplicationTags/recipient_batch",
    "TestRqliteMailgunApplicationTags/mime_recipient_batch",
    "TestRqliteBlindRecipientCaptureAndRecovery/compression-0",
    "TestRqliteBlindRecipientCaptureAndRecovery/compression-1",
    "TestRqliteSMTPApplicationMetadata/compression-0",
    "TestRqliteSMTPApplicationMetadata/compression-1",
    "TestStoreRollsBackSummaryOnDataFailure/uncompressed",
    "TestStoreRollsBackSummaryOnDataFailure/compressed",
    "TestDeleteAllRollsBackEveryTableOnFailure/data",
    "TestDeleteAllRollsBackEveryTableOnFailure/tags",
    "TestDeleteAllRollsBackEveryTableOnFailure/links",
    "TestStandaloneListsAndSearchRejectUnreadableRows/email_read",
    "TestStandaloneListsAndSearchRejectUnreadableRows/email_metadata",
    "TestStandaloneListsAndSearchRejectUnreadableRows/sms",
    "TestStandaloneListsAndSearchRejectUnreadableRows/webhook",
]
REPEAT = 3
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--tools-image", required=True, help="Local Go tools image with Python 3")
parser.add_argument("--module-cache", type=Path, required=True, help="Existing Go module cache")
parser.add_argument("--build-cache", type=Path, required=True, help="Writable Go build cache")
args = parser.parse_args()
module_cache = args.module_cache.resolve(strict=True)
build_cache = args.build_cache.resolve(strict=True)
if not module_cache.is_dir() or not build_cache.is_dir():
    raise SystemExit("Go cache paths must be directories")

suffix = secrets.token_hex(8)
name = "mim-devlab-rqlite-storage-" + suffix
label = "org.mim.devlab.rqlite-storage=" + suffix
pending_signal = 0


def stop(signum, _frame):
    global pending_signal
    pending_signal = signum


signal.signal(signal.SIGINT, stop)
signal.signal(signal.SIGTERM, stop)


def run(command, *, data=None, timeout=30, check=True):
    if pending_signal:
        raise SystemExit(128 + pending_signal)
    result = subprocess.run(command, input=data, text=True, capture_output=True, timeout=timeout, start_new_session=True)
    if pending_signal:
        raise SystemExit(128 + pending_signal)
    if check and result.returncode:
        raise RuntimeError(f"{command[0]} {command[1]} failed ({result.returncode})")
    return result


def python_in_node(source):
    return run(["docker", "run", "--rm", "-i", "--pull=never", "--label", label, "--network", "container:" + name,
                "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", args.tools_image, "python3", "-"], data=source)


ready_script = r'''
import time,urllib.request
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
for _ in range(120):
    try:
        with opener.open("http://127.0.0.1:4001/readyz?leader",timeout=1) as response:
            if response.status==200:break
    except Exception:pass
    time.sleep(.2)
else:raise RuntimeError("rqlite leader was not ready")
'''
identity_script = r'''
import json,urllib.request
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
names=["blind_rqlite_mailbox", "tag_scope_rqlite_mailbox", "tag_identity_rqlite_mailbox", "tag_capture_rqlite_mailbox", "postmark_tag_rqlite_mailbox", "mailgun_tag_rqlite_mailbox", "sendgrid_category_rqlite_mailbox", "sendgrid_schedule_rqlite_scheduled_emails", "smtp_metadata_rqlite_mailbox", "scheduled_rqlite_scheduled_emails", "smtp_schedule_rqlite_scheduled_emails", "smtp_unique_rqlite_scheduled_emails", "smtp_timed_rqlite_scheduled_emails", "smtp_substitution_rqlite_scheduled_emails", "smtp_recipient_variables_rqlite_scheduled_emails", "smtp_recipient_container_rqlite_scheduled_emails", "direction_rqlite_sms_mailbox", "literal_tag_search_mailbox", "bulk_delete_missing_mailbox", "store_atomic_uncompressed_mailbox", "mime_limit_standalone_mailbox", "delete_all_atomic_links_mailbox", "standalone_unreadable_sms_sms_mailbox", "auto_prune_failure_mailbox", "auto_prune_tag_failure_mailbox", "auto_prune_overlap_mailbox", "auto_prune_age_only_mailbox", "auto_prune_bad_size_mailbox", "auto_prune_no_candidates_mailbox", "auto_prune_demo_mailbox", "auto_prune_concurrent_mailbox", "auto_prune_bounded_mailbox", "auto_prune_combined_bound_mailbox", "retention_rqlite_race_mailbox"]
placeholders=", ".join("?" for _ in names)
body=json.dumps([[f"SELECT COUNT(*) FROM sqlite_master WHERE type = ? AND name IN ({placeholders})", "table", *names]]).encode()
request=urllib.request.Request("http://127.0.0.1:4001/db/query",data=body,headers={"Content-Type":"application/json"})
with opener.open(request,timeout=5) as response:result=json.load(response)
if result["results"][0]["values"][0][0]!=len(names):raise RuntimeError("test fixtures were not found in rqlite")
'''
result = {"status": "FAIL", "rqlite_image": RQLITE, "test_id": suffix}
print(json.dumps({"event": "start", "test_id": suffix}), flush=True)
try:
    for image in (RQLITE, args.tools_image):
        run(["docker", "image", "inspect", image, "--format", "{{.Id}}"])
    result["source_head"] = run(["git", "-C", str(ROOT), "rev-parse", "HEAD"]).stdout.strip()
    result["source_dirty"] = bool(run(["git", "-C", str(ROOT), "status", "--porcelain"]).stdout.strip())
    result["tools_image_id"] = run(["docker", "image", "inspect", args.tools_image, "--format", "{{.Id}}"]).stdout.strip()
    run(["docker", "run", "-d", "--pull=never", "--name", name, "--label", label,
         "--network", "none", "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
         "--tmpfs", "/rqlite/file:rw,nosuid,size=128m,uid=1000,gid=1000", "--tmpfs", "/tmp:rw,nosuid,size=16m,mode=1777",
         RQLITE, "-node-id=1", "-http-addr=127.0.0.1:4001", "-http-adv-addr=127.0.0.1:4001",
         "-raft-addr=127.0.0.1:4002", "-raft-adv-addr=127.0.0.1:4002"])
    if run(["docker", "inspect", name, "--format", "{{.HostConfig.NetworkMode}}"]).stdout.strip() != "none":
        raise RuntimeError("rqlite node is not network-isolated")
    python_in_node(ready_script)
    pattern = "^(" + "|".join(TESTS) + ")$"
    test = run(["docker", "run", "--rm", "--pull=never", "--label", label, "--network", "container:" + name,
                "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--tmpfs", "/tmp:rw,exec,nosuid,size=256m,mode=1777",
                "-v", f"{ROOT}:/src:ro", "-v", f"{module_cache}:/go/pkg/mod:ro", "-v", f"{build_cache}:/root/.cache/go-build",
                "-w", "/src", "-e", "GOPROXY=off", "-e", "MP_TEST_DATABASE=http://127.0.0.1:4001", "-e", "MIM_DEVLAB_RQLITE_RETENTION_TEST=1", "-e", "MIM_DEVLAB_RQLITE_BCC_TEST=1", "-e", "MIM_DEVLAB_RQLITE_TAG_TEST=1", "-e", "MIM_DEVLAB_RQLITE_SMTP_METADATA_TEST=1", "-e", "MIM_DEVLAB_RQLITE_SCHEDULE_TEST=1", "-e", "MIM_DEVLAB_RQLITE_SMTP_SCHEDULE_TEST=1", "-e", "MIM_DEVLAB_RQLITE_SMS_DIRECTION_TEST=1", args.tools_image,
                "go", "test", "-race", "-json", "-p", "1", f"-count={REPEAT}", "-run", pattern, "./internal/storage", "./internal/postmark", "./internal/mailgun", "./internal/sendgrid", "./internal/smtpd"], timeout=180, check=False)
    counts = {test_name: 0 for test_name in TESTS + SUBTESTS}
    failed = []
    for line in test.stdout.splitlines():
        event = json.loads(line)
        test_name = event.get("Test")
        action = event.get("Action")
        if test_name in counts and action == "pass":
            counts[test_name] += 1
        if action in ("fail", "skip"):
            failed.append(test_name or event.get("Package", "unknown"))
        if action == "output" and ("smtp_recipient_variables_rqlite_test.go:" in event.get("Output", "") or "smtpapi_substitutions_rqlite_test.go:" in event.get("Output", "") or "scheduled_email_unique_rqlite_test.go:" in event.get("Output", "") or "scheduled_capture_rqlite_test.go:" in event.get("Output", "") or "scheduled_email_rqlite_test.go:" in event.get("Output", "") or "application_metadata_test.go:" in event.get("Output", "") or "categories_rqlite_test.go:" in event.get("Output", "") or "tag_exact_search_test.go:" in event.get("Output", "") or "tag_capture_rqlite_test.go:" in event.get("Output", "") or "tag_scope_rqlite_test.go:" in event.get("Output", "") or "tag_identity_rqlite_test.go:" in event.get("Output", "") or "email_tag_capture_rqlite_test.go:" in event.get("Output", "") or "email_capture_rqlite_test.go:" in event.get("Output", "") or "bulk_delete_safety_test.go:" in event.get("Output", "") or "store_safety_test.go:" in event.get("Output", "") or "mime_limit_test.go:" in event.get("Output", "") or "scoped_read_errors_test.go:" in event.get("Output", "") or "cron_retention_test.go:" in event.get("Output", "") or "cron_rqlite_concurrent_test.go:" in event.get("Output", "") or "--- FAIL" in event.get("Output", "")):
            print(event["Output"].strip(), flush=True)
    if test.returncode or failed or any(count != REPEAT for count in counts.values()):
        raise RuntimeError("storage tests failed, skipped or did not all run")
    python_in_node(identity_script)
    result.update(status="PASS", database_identity="PASS", test_counts=counts)
except Exception as error:
    result["reason"] = str(error)
finally:
    signal.signal(signal.SIGINT, signal.SIG_IGN)
    signal.signal(signal.SIGTERM, signal.SIG_IGN)
    try:
        listed = subprocess.run(["docker", "ps", "-aq", "--filter", "label=" + label], capture_output=True, text=True, timeout=15)
        if listed.returncode == 0:
            for container in listed.stdout.splitlines():
                subprocess.run(["docker", "rm", "-f", container], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=20)
        remaining = subprocess.run(["docker", "ps", "-aq", "--filter", "label=" + label], capture_output=True, text=True, timeout=15)
        result["cleanup"] = "PASS" if listed.returncode == 0 and remaining.returncode == 0 and not remaining.stdout.strip() else "FAIL"
    except (OSError, subprocess.TimeoutExpired):
        result["cleanup"] = "FAIL"
    if result["cleanup"] != "PASS":
        result["status"] = "FAIL"
        prior = result.get("reason", "")
        result["reason"] = (prior + "; " if prior else "") + "test resource cleanup could not be verified"
    print(json.dumps(result), flush=True)
if pending_signal:
    raise SystemExit(128 + pending_signal)
if result["status"] != "PASS" or result["cleanup"] != "PASS":
    raise SystemExit(1)
