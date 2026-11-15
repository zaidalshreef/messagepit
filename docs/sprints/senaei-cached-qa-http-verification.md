# Selected application: isolated cached-QA HTTP email challenge

Snapshot: 15 November 2026. This is a local acceptance of the selected unchanged source, not confirmation of the current remote branch or a deployed environment. The earlier [local `mim/qa` failure](senaei-host-runtime-verification.md) remains a separate result.

## Candidate and isolation

- The selected cached `origin/mim/qa` ref was `242cd53a4acc1e868a9937ab27bb636249c6e118`. It does not contain the unresolved middleware reference and duplicate class identified in the earlier local `mim/qa` candidate `c7e3d6cd3741bc7cd7325f23b5f33154d0dea8d5`. A cached remote-tracking ref does not establish the current remote branch.
- The app was extracted from that commit into a temporary directory. Its Composer manifest and lockfile SHA-256 values were `bd0244059013a12604747869d999e2ff8e1e1982f21c009260f4c97507674a62` and `bf296f5555ed6e5fd31ab8fa9b3eea253bf80fb09467eb43cc18dca142415905`. Composer 2.9.8 installed with scripts and plugins disabled; the platform check passed and all 195 production package names and versions matched the lockfile. This name/version comparison does not independently verify every package byte. All 4,686 archived non-vendor files matched their pre-install hashes afterward, with no additions outside `vendor`.
- The temporary PHP 8.3.36 runtime and DevLab binary were reused from the [previous isolated check](senaei-host-runtime-verification.md). The DevLab binary was built from `fef6e40ac83dc898068a0d8f4b0dc2ccedb4e806` and had SHA-256 `63cbb389b4300a083e9bfb322a1d0b724245901f279e5f50261d273dfc570304`. No image was built and no container was started or restarted for this check.
- Disposable processes used synthetic credentials, local-account workspaces and separate SQLite databases. The application sandbox allowed outbound connections only to the temporary loopback SMTP port and denied reads from the consumer checkout; network, bind, read and write negative controls passed before the test. SMTP authentication was explicitly permitted without TLS on loopback. The application's and SMTP listener's process ownership was checked before requests were sent.

## Results

Both an uncached run and a separate cached-configuration run passed against fresh synthetic databases. In each run:

1. The unchanged application's health endpoint returned HTTP 200.
2. A real `POST /api/challenges/email` returned HTTP 201 and produced exactly one captured message in its assigned DevLab environment; a second environment contained none.
3. The captured OTP was submitted to the application's challenge-verification route, which returned HTTP 200. The synthetic application database contained the matching challenge with `passed_at` set.

`artisan config:cache` succeeded on this candidate. The cached run retained the generated cache when the HTTP process started, and a separate bootstrap probe confirmed Laravel loaded configuration from that cache. The challenge sends synchronously; the [earlier SMTP drill](senaei-smtp-verification.md) separately exercised a synthetic queued mailable and worker restart with this lockfile. This check does not establish a deployed queue, TLS for this particular HTTP flow, or any other application route.

The prior local `mim/qa` candidate's cached startup and HTTP challenge remain **FAIL** as recorded; passing a different cached reference does not repair that source. The current remote ref, actual QA deployment, deployed settings and other applications remain unverified.

All owned processes stopped after each run. The current consumer checkout's status hash matched the previous snapshot; it was not modified by the drill. The synthetic fixture, archives, databases and logs were moved to the system Trash after verification, and no user application or live DevLab data was used.
