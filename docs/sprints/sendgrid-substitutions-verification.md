# Personalized email content

Status: locally implemented and checked on 14 November 2026 on the working tree based on `d9eb3ec`. All messages, accounts and credentials were synthetic. This is a local capture workflow, not real delivery or a claim of complete provider compatibility.

## Contract

Each Mail Send personalization may contain an object of literal substitution tags and string values. The selected personalization's tags replace matching text in its subject, content parts, and reply-to addresses and display names before the resulting message is stored in the existing inbox. All To recipients in one personalization share those values. Other personalizations use their own values. Custom headers, metadata and attachments are not substituted. Matching is literal, longest-tag-first for overlaps and nonrecursive; those two ordering rules are DevLab behavior and have not been compared with a live provider.

Up to 550 pairs and 100,000 UTF-8 bytes of decoded keys and values are accepted per personalization, following the limits in the [provider error reference](https://www.twilio.com/docs/sendgrid/api-reference/mail-send/errors). Empty keys, duplicate tag keys, null or non-string values, invalid UTF-8 and invalid JSON surrogate escapes are rejected. An empty object and empty string values are permitted. Substituted subjects and reply-to fields are validated again before any capture, preventing invalid or injected headers. At this candidate, `template_id`, `dynamic_template_data`, `send_at`, and message-level `substitutions` were unsupported. The later [reusable template workflow](email-template-workflow.md) adds a bounded local template subset; scheduling and message-level substitutions remain open.

DevLab bounds the combined rendered subject, content and reply-to data across To-recipient captures to 32 MiB for substitution requests in every mode; an expansion beyond this limit returns 413 before storage. The existing workspace limit additionally bounds complete generated capture data. The substitution budget excludes attachments and other headers and is not a process-wide or concurrent-request memory guarantee. Standalone storage can retain earlier recipients if a later storage operation fails. Retrying an uncertain or partially stored request can create duplicates.

## Verification

- **FAIL, then PASS:** the new three-mode local SQLite test originally received 400 for supported personalization substitutions. The rerun verifies distinct recipient subjects, plain and HTML bodies, Arabic text, reply-to addresses and names, unchanged metadata and attachments, and nonrecursive replacements.
- **PASS:** malformed values, duplicate tag keys, invalid Unicode, the 550-item and 100,000-byte limits, header injection and oversized expanded content are checked. A later invalid personalization produces no partial capture, and a valid request succeeds afterward.
- **PASS:** injected SQLite failures and in-flight token revocation exercise the existing storage path with substitutions. Scoped batches roll back; standalone failure on a later recipient can retain the earlier capture. Removing the fault permits a later request. Selected checks ran with the race detector.
- **PASS:** the official Node SDK 8.1.6 used isolated, network-disabled open and local-account instances over loopback HTTP. The SDK submitted different values for two recipients; the captured subjects, text, HTML and reply names matched. Invalid header substitution was rejected without partial capture, another environment stayed empty, and viewer and revoked credentials were denied. No external provider was contacted.
- **PASS:** the full Go suite and Go vet passed on the final application and test source. Both JavaScript fixtures passed syntax checks; the previous SDK attachment, metadata, headers and unsupported-field regression also passed in separate network-disabled open and local-account instances. No UI code or application image changed.
- **RETRY, then PASS:** an integrity-checked online database backup preceded the source-mounted preview restart. Its first readiness probe received an empty response during startup; the same readiness check then returned 200. A second snapshot matched the first in schema and rows across 23 tables, and the served frontend asset matched the local build. Restarting may end in-memory sessions and pending notifications.

To repeat the isolated SDK checks with a cached `@sendgrid/mail@8.1.6` installation, cached Go modules/builds, Docker and the local Go and Node images:

```sh
scripts/verify-sendgrid-categories.sh <sdk-directory> <go-module-cache> <go-build-cache>
```

At this candidate, broader provider behavior, dynamic templates, scheduling, other SDK versions, live-provider semantics, real delivery, a physical mobile browser and release acceptance were unverified. See the later [template workflow](email-template-workflow.md) for its limited local coverage and remaining gaps.
