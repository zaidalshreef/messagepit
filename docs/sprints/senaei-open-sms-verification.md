# Senaei SMS capture in an open workspace

This local drill checks the selected Senaei SMS service against a disposable open MIM DevLab workspace. It does not establish acceptance of a deployed application or complete OurSMS compatibility. The [local-account drill](senaei-sms-verification.md) separately covers authenticated capture and HTTPS.

## Source and setup

- The service, interface and helper were extracted read-only from local `mim/qa` commit `c7e3d6cd3741bc7cd7325f23b5f33154d0dea8d5`; the SMS service SHA-256 was `5a75a7f8e3ff9fbe33aab412cc6cfb1546d69454a452d8542798b3868aeb8470`. The local checkout was on another branch and remained untouched. This does not establish the current remote QA revision.
- The test instantiated the extracted service with a local Laravel HTTP client and its existing `vendor` directory mounted read-only. Those dependencies differ from the QA lockfile; see the [dependency comparison](senaei-sms-verification.md). It did not bootstrap the full application or verify the deployed dependency set, worker configuration, telemetry or network.
- DevLab ran from the working source in disposable containers with a synthetic SQLite database and loopback-published test ports. No images were rebuilt, no real application settings or messages were used, and temporary containers and state were removed.
- The test compared the application's worktree-status hash and selected source, Composer and vendor metadata hashes before and after. Both comparisons passed. This checks those selected files and worktree status, not every file in the application checkout.

## Results

- **PASS — Default capture:** with an empty token and no selected default, the extracted service captured in the legacy default environment and did not write to the newly created project environment.
- **PASS — Configured environment:** setting `MP_OPEN_CAPTURE_ENVIRONMENT` on DevLab and restarting it routed the same service into the intended environment without changing the service source. Two recipients retained the complete synthetic multiline message; an empty token and a synthetic placeholder token were accepted.
- **PASS — HTTP environment selection:** a separate client using `X-DevLab-Environment` captured into another environment; an unknown environment was rejected without changing either count. The inspected Senaei service does not send that header.
- **PASS — Connection guide:** synthetic open and local-account Chromium sessions found the Senaei runtime settings and mode-specific token guidance. An administrator saw the credential-management link; a viewer saw the instruction to ask an administrator. Both sessions passed selected Arabic RTL, dark theme and 320-pixel overflow checks. The English guide was also inspected at desktop width.
- **PASS — Copy regression:** keyboard copy, rejection feedback, switching environments while a copy was pending, and the manual-copy fallback passed in a separate disposable open workspace.
- **PASS — Focused Go tests:** `TestObservedSMSClientContractAndIsolation` and `TestOpenWorkspaceProjectsCaptureAndAIWithoutCredentials` passed locally.

The original browser checks **failed** in both workspace modes because no Senaei SMS setup section was present. They passed after the connection guide was added. The adapter already supported open workspaces; the previous documentation incorrectly described it as local-account only.

## Repeat the client drill

The script needs Docker, cached `golang:1.25.14` and `php:8.3-cli-alpine3.23` images, the local Go caches used by the script, and an existing application vendor directory. It does not pull images or alter the selected application checkout.

```sh
python3 scripts/verify-senaei-sms-open.py \
  --app-repository /path/to/senaei/backend \
  --source-ref mim/qa
```

Open-mode HTTPS, other browsers and physical mobile devices, native-language review, the actual Senaei deployment, other clients and provider delivery behavior remain unverified by this drill.
