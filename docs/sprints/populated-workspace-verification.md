# Populated workspace verification

Date: 13 November 2026. Application candidate: `27ef659` plus the test fixture in this change. The user requested extensive group, user, project and environment testing with a large synthetic dataset, confined to disposable test workspaces. The verifier creates its own source-mounted container, local-account database and loopback-only published ports; it cannot be pointed at an existing workspace. It does not rebuild an application image or modify the preview database.

## Dataset and checks

The full run seeded **35 local users, 8 groups, 32 projects, 96 environments and 96 API mock rules**. It captured **931 emails** through the SendGrid-compatible API and SMTP, **192 SMS messages** through the MIM adapter and **288 webhooks**: 1,411 initial records. A separate burst added **48 concurrent email, SMS and webhook captures** across two environments. All identities, addresses, bodies and credentials were synthetic; no email or SMS was delivered externally.

- Each group has viewer, developer, project administrator and group-only accounts. One additional user belongs to two groups with different project roles. The checks sign in as every seeded account, verify the visible groups and projects, and test allowed and denied email, SMS, webhook and mock-rule reads for every seeded environment. They also check cross-group and cross-environment access, service viewer-token scope and capture denial.
- The drill compares the created accounts, memberships, grants, environments, mock responses and capture counts to the seed; checks metadata search against its own and another environment; verifies unique records across a two-page email result; and checks webhook credential-header redaction. The concurrent burst verifies both counts and individual markers.
- Negative and lifecycle cases include duplicate users, groups, projects and environments; a project grant to a nonmember; viewer and developer management limits; developer mock creation/deletion; account disablement and session invalidation; project-role revocation; group-member removal and cascading project-role removal; empty versus nonempty group deletion; password reset; and service-token revocation. The additional check that disablement removes group membership and project grants passed in the focused rerun.
- Chromium exercised the populated project and account lists, group membership, project search, email pagination and metadata search. It also created a synthetic user, group, project, environment and role through the UI, signed in as that user, and opened the new environment. A separate seeded viewer saw only its granted project. English desktop and 320-pixel Arabic/RTL dark layout were checked; a synthetic screenshot was saved separately.

## Evidence and limits

- **PASS:** The complete dataset and browser drill passed on Docker client/server 29.8.2 using the cached `golang:1.25.14` image (`sha256:699337d620559a59b4a2bb298ad59611e535d2ee755a34cf2d2a98f37578dc80`). A smaller rerun passed the extra account-disablement checks. The existing sign-in limiter was retained; the fixture waited for it when needed.
- **PASS:** A deliberately failing browser command returned a failure, and the fixture still removed its container and temporary database. No matching fixture container remained afterward. Frontend lint and Python syntax checks passed. The application Go suite and focused provider checks were run for the preceding application candidate, not repeated for this test-only change.
- **Not established:** This is a bounded local fixture, not exhaustive coverage of every input, provider, operating system, browser, assistive technology, PWA background delivery, TLS deployment or real application integration. The earlier Twilio fixture lock was separately investigated with a [controlled writer](twilio-fixture-lock-verification.md); this drill's successful concurrent MIM SMS test does not establish Twilio production behavior.

## Repeat locally

Build the frontend assets first. The verifier needs Docker, the cached Go image, existing Go module and build caches, and optionally the Playwright CLI wrapper. By default it uses `../messagepit-go-mod` and `../messagepit-go-build`; supply `--module-cache` and `--build-cache` for other cache locations. Use `--quick` for two groups while retaining role, pagination and concurrency checks.

```sh
python3 scripts/verify-populated-workspace.py \
  --browser-cli /path/to/playwright_cli.sh \
  --artifacts-dir /path/to/existing/synthetic-artifacts
```

Omitting `--browser-cli` explicitly reports the browser checks as **SKIP**. `--artifacts-dir` is optional and creates a uniquely named directory for a synthetic screenshot. Test-only HTTP and SMTP authentication are enabled on loopback for this disposable instance. The fixture removes its uniquely named container and temporary database on ordinary completion or interruption; an uncatchable process kill or unavailable Docker daemon may require manual cleanup of a container labeled `mim-devlab-fixture=populated-workspace`.
