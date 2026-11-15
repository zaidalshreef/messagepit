# Mailpit compatibility baseline

On 12 November 2026, a synthetic SMTP/MIME fixture was sent to isolated standalone instances of MIM DevLab at `05d110d` and Mailpit `v1.33.1` (`3bc38efc5c4687659b9099eb2c8d8f6e76113f11`). The upstream macOS ARM64 release archive was verified against its GitHub release SHA-256, `15703838762355d42befeb1c942f3a5cc53bcf1fa3ba6abc216a05dd254a8ac2`. Both instances accepted the SMTP envelope and exposed the message through `GET /api/v1/message/latest`.

- **FAIL — Bcc preservation:** with an existing Bcc header and a second envelope-only recipient, Mailpit exposed both blind recipients. DevLab exposed only the original recipient and produced a malformed leading comma in the raw Bcc header.
- **FAIL — encoded attachment filename:** Mailpit exposed the attachment named `café.txt` from an RFC 2231 `iso-8859-1` filename parameter. DevLab omitted the attachment from its message response.
- **PASS, limited scope:** the tested sender display name, subject, text body and empty-mailbox `latest` response agreed. This is not a complete SMTP, MIME or upstream API compatibility matrix.

The isolated test processes were stopped after the comparison. The synthetic fixture, upstream checkout and response samples were retained in the local `mailpit-upstream-v1.33.1.JU7sae` working directory.

## Focused rerun

On the same date, the changes based on `c427f14` corrected Bcc header composition and adapted Mailpit's RFC 2231 media-parameter handling to the existing enmime version. The same standalone SMTP/API fixture was rerun against the same upstream release and a fresh source-mounted DevLab instance. Both accepted the message, returned both Bcc recipients, and exposed the `café.txt` attachment with matching type and size. The checked sender, recipient, subject, body and response statuses also matched. Rerun output is retained in `../mailpit-compat-rerun.TrALO0/results.jsonl`; Received headers differed as expected for the separate hosts.

- **PASS:** Regression tests cover existing and envelope-only Bcc recipients in standalone and scoped storage. MIME tests cover ISO-8859-1, Windows-1252, UTF-8, continuations, a content-type name and a plain filename, including inspection, search, download bytes and unchanged raw email. Malformed continuations retain the existing parser's result.
- **PASS:** A separate local-account instance accepted authenticated SMTP into one project. Its authorized user could inspect, search and download the attachment; a user assigned to another project received 404, and anonymous access received 401. Scoped active attachments remained downloads with content sniffing disabled, including a filename containing encoded CR/LF characters.
- **PASS:** The complete Go suite ran with `go test ./... -count=1` in an isolated container. Existing messages are reparsed on inspection; the existing `reindex` command updates filename search text for older messages. A synthetic older-index fixture verified that recovery.

These checks close the two observed fixture failures, not the complete SMTP, MIME, browser, or upstream compatibility scope. The older enmime version does not provide Mailpit's newer MIME-part-count option; this change does not add that separate limit.

The Bcc fix applies to new captures. A missing envelope recipient cannot be reconstructed from an older captured email alone if it was not stored in that email.

## Selected versioned matrix fixture

The reusable [`verify-mailpit-matrix.py`](../../scripts/verify-mailpit-matrix.py) compares the selected standalone workflows using a pinned Mailpit v1.33.1 macOS ARM64 binary and a separately supplied DevLab binary. It verifies the reference binary SHA-256, starts each native process with separate temporary SQLite data, and enables HTTP, SMTP and POP3 on distinct loopback ports. It checks that its own process holds the listeners. For each HTTP connection it also checks that the server end of that established connection belongs to the spawned process before sending request bytes; inspection failure closes the socket and aborts that operation. The client uses that same socket, does not reconnect automatically, use a proxy or follow redirects. SMTP and POP3 connections receive the same ownership check before their server greetings are read or fixture commands are sent. The fixture disables unrelated DevLab listeners and stops its processes on normal completion or interruption. Forced termination or machine failure can interrupt cleanup. No SMTP relay or forwarding is configured.

The fixture reuses the original synthetic MIME message, with two additional messages for pagination and updates. It compares SMTP acceptance, list and search results, selected message and Bcc fields, headers, raw MIME and attachment bytes, POP3 authentication/listing/retrieval, read-state updates and selected deletion. It also checks an intentional malformed-delete difference on disposable data. Results contain the binary hashes and a caller-supplied DevLab commit label; that label alone does not prove how the binary was built.

On macOS ARM64 with Python 3.11 or later and `lsof`, run it with binaries built or obtained separately:

```sh
python3 scripts/verify-mailpit-matrix.py --mailpit /path/to/pinned/mailpit \
  --devlab /path/to/devlab --devlab-revision FULL_SOURCE_COMMIT
```

The fixture prints its observations and exits nonzero for an unexpected mismatch, an unmet expected result or a fixture error. It is a selected local comparison, not full Mailpit protocol, API, security or deployment parity.

### Preliminary integrated-search run

On 15 November 2026, the selected cases passed against DevLab source `e0722704066b6d604eb1928becb58e14dce591c7`, built as a temporary native binary with SHA-256 `1d45988ba99efd657da6cb047b1b095d33839026da5f4d40f1b712557f09db46`, and the pinned upstream binary. The [recorded observations](mailpit-matrix-e0722704.json) include the expected difference for `DELETE /api/v1/messages` with an unknown `ID` field: Mailpit returned 200 and deleted both remaining synthetic messages, while DevLab returned 400 and retained them. No other selected mismatch was observed. This source predates the subsequent malformed-metadata follow-up.

### Final selected matrix run

On 15 November 2026, the selected comparison passed against DevLab source `7e0103d7fe9ac4658513755824d1236dc69fccac` and the same pinned Mailpit v1.33.1 binary. The DevLab binary SHA-256 was `f1838d1838ea067cec0297dd1401ee08e0313d554e986baec7d22f518c06c5b3`; the fixture SHA-256 was `a1b0700d343d19dc8168049bca57ba7d8a51e58c0b160670ac5f7f5b4c4d87db`. The [final observations](mailpit-matrix-7e0103d7.json) record no unexpected differences or failed expectations. The malformed-delete behavior remains the intentional difference described above.

The candidate was cross-built from that source with Go 1.25.14 in the existing source-mounted development container, using `GOPROXY=off`, `GOOS=darwin`, `GOARCH=arm64`, `CGO_ENABLED=0` and `GOFLAGS=-buildvcs=false`, then run as a temporary native process on the host. Both applications used independent synthetic databases and loopback listeners, and their processes and temporary workspaces were cleaned up. No delivery service was configured. The final source includes the scoped search fixes; the [Unicode](scoped-unicode-address-search-verification.md) and [decoded address](scoped-decoded-address-search-verification.md) checks provide their separate evidence, because this standalone comparison does not exercise scoped address filters.

### Connected-socket guard rerun

The earlier fixture checked listener ownership before opening connections. That left a race if another local service took a released port; a focused synthetic reproduction confirmed that the old fixture sent a DELETE to such a service. The earlier observations and their fixture hashes remain recorded above, but do not establish the connected-socket guard.

On 15 November 2026, the guarded fixture passed the same selected comparison against DevLab source `9352585dffd62a0a129c1fc0c90982b879a26295` and the pinned reference. Its fixture SHA-256 was `0688b4cf52d006a4af8da3d4e5368c9e122f4775934dc94657be1a0c5bde1423`; the temporary DevLab binary SHA-256 was `f1838d1838ea067cec0297dd1401ee08e0313d554e986baec7d22f518c06c5b3`. The [guarded observations](mailpit-matrix-9352585d-guarded.json) contain no unexpected differences or failed expectations, and retain the expected strict-delete difference. The candidate was built with the same offline cross-build settings as the preceding run; its application binary was unchanged.

The focused guard tests run with `PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p test_verify_mailpit_matrix.py -v`. They verify that the owning process receives a DELETE, a replacement listener receives no bytes even while the original process remains alive, inspection failure sends no bytes, and a closed verified connection is not reopened.

### Result and pre-greeting guard rerun

The earlier guarded fixture checked SMTP and POP3 ownership after their greetings had been read. It also could report success if both runs produced the same cleanup error after recording complete observations. No such error appears in the earlier guarded result, but that result does not prove the error path. Focused regression tests now check that any fixture error makes the command fail, including identical cleanup errors, and that greetings and commands from wrong-owner SMTP and POP3 listeners are not parsed or sent.

On 15 November 2026, the selected comparison passed again against integrated DevLab source `fef6e40ac83dc898068a0d8f4b0dc2ccedb4e806` with the pinned reference. The [new observations](mailpit-matrix-fef6e40a-guarded.json) have fixture SHA-256 `17ee87e32e537f38f4e9881d007921eecc9ee08f45ef471cd4924c062d67afbc` and candidate binary SHA-256 `f1838d1838ea067cec0297dd1401ee08e0313d554e986baec7d22f518c06c5b3`. No fixture errors, expectation failures or unexpected differences were recorded; the strict-delete difference remains. The candidate used the same offline cross-build settings and disposable local processes as the preceding run.

The two systems do not have equivalent workspace models. In DevLab local-account mode the legacy instance-wide mailbox is restricted to system administrators; other authorized users use project/environment routes. Open-workspace mode has no sign-in. DevLab rejects unscoped POP3 credentials when either workspace mode is enabled, while the compared standalone mode can enable POP3. These are deliberate local boundaries, not upstream parity assertions; see the [scoped access](scoped-channel-access-verification.md) and [mailbox protocol](mailbox-protocol-decision.md) checks.

The comparison does not cover every API route, SMTP authentication or TLS, POP3 TLS, concurrent mailbox mutation, provider delivery, browsers or deployed applications. The [scoped Unicode address-filter checks](scoped-unicode-address-search-verification.md) exercise a DevLab-only workspace behavior without a comparable upstream project API. Dynamic IDs, dates and server-generated `Received` headers are not compared as byte-identical values.
