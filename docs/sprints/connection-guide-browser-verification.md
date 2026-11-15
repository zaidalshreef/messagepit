# Connection guide browser verification

On 15 November 2026, the browser walkthrough below passed against source commit `effd9b7c3cae30e1b7dcd348c21f08c2afec332a`, with a native macOS arm64 executable (SHA-256 `ad9c546c28ca9a9bf7a51e48e533917b0584307de911ad887ffcd740a95968f0`) built from that source and its locally built frontend. The walkthrough used Chrome `157.0.8103.51` in headless mode and Playwright CLI. These results apply to this candidate; later changes need their own focused checks.

- **PASS — open workspace:** Synthetic group, projects and environments; English connection guide; selected environment and reload; environment-header guidance for unauthenticated SMS status capture; no credential-management action; Arabic SMS guidance, RTL and dark mode at 320 px without horizontal document overflow.
- **PASS — local-account workspace:** The same guide and environment checks; Basic authentication guidance for SMS status capture and Bearer guidance for the other illustrated capture routes; the administrator can see the credential-management action. An issued synthetic credential is absent from the guide. A separate viewer sees the request-an-administrator message, cannot manage credentials, and cannot open another project's guide or environment messages.
- **PASS — browser runtime:** No uncaught page exception occurred in the main guide walkthrough. Both fixtures returned `PASS` when rerun using the checked-in browser runner.

The runner creates fresh, disposable SQLite databases, users, projects and environments, uses an isolated browser profile, and deletes its temporary files after execution. Its loopback gateway owns the browser-facing listener and verifies that each backend connection belongs to the spawned test process before sending request bytes. The browser walkthrough captures no screenshots. It starts and stops only its own native test process; no container was rebuilt, restarted or reconfigured, and no live preview was touched. The binary was staged in a uniquely owned temporary directory inside the already-running development container for copying to the host.

Run against a native executable built from the candidate and a local Playwright CLI wrapper:

```sh
PYTHONDONTWRITEBYTECODE=1 python3 scripts/verify-connection-guide-browser.py \
  --binary /absolute/path/to/devlab \
  --playwright-cli /absolute/path/to/playwright_cli.sh
```

The executable must include the candidate's frontend assets. The runner uses `lsof`, Chrome, cached Playwright CLI dependencies and loopback networking. All test credentials are synthetic. It uses HTTP with insecure local authentication explicitly enabled for this disposable fixture.

**Initial setup failures and rerun:** The first binary build targeted the container's read-only source mount; building under a uniquely owned temporary container directory and copying the executable out succeeded. The first open-mode startup rejected an administrator password because local authentication was disabled; setting that password only for local-account mode fixed the fixture. The first browser launch exceeded the Unix socket path limit; a short temporary socket directory fixed it. After formatting the fixture, a rerun failed because Playwright CLI's expression parser rejected the added trailing semicolon; the runner now strips that terminator when creating the temporary fixture. Both complete workspace cases then passed, including the checked-in runner rerun.

**Limits:** This checks the displayed guide and selected UI/authorization boundaries, not message submission or the actual SMS receiver's authentication behavior. The separate [SMS status guidance evidence](sms-status-connection-guidance.md) records focused receiver tests for the earlier candidate. It does not establish HTTPS/TLS or proxy behavior, physical mobile devices, screen-reader accessibility, native Arabic review, or credential issuance across navigation and scope changes. Credential issuance scope was being addressed separately when this walkthrough ran.
