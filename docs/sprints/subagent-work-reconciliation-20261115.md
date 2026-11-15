# Subagent work reconciliation — 15 November 2026

The integration worktree was reviewed at `93005e08`, with the later integration
changes through `a43d27c6` noted below. The review compared linked worktrees,
branch history, stable patch IDs, and selected differing source and evidence. It
does not make a release or end-to-end acceptance claim. No worktree, source copy,
ignored build output, running preview, or historical failure record was removed.

The backlog remains **48 checked, 40 current-release open, and 15 deferred**.
The checked entries reflect their documented bounded acceptance; unchecked items
remain open when implementation, integration, or evidence is still missing.
The tracker now describes template layouts and client update/delete, selected
template reads, scheduled SMS, and SQLite stored-email copy/resend as implemented
with their existing limits. The wider compatibility and rqlite work remains open.

## Integrated focused follow-ups

- SMTP batch controls: candidate `918edb51`, integrated as `8f4ebf4b`.
  See [scheduled batch evidence](scheduled-email-batch-workflow.md).
- MIM light theme: candidate `f8d8d9d9`, integrated as `96fdcc78`.
  See [theme evidence](light-theme-mim-verification.md).
- Case-distinct local email callbacks: candidate `9fc1c66a`, integrated as
  `a43d27c6`. The [recipient identity evidence](email-recipient-identity-verification.md#case-distinct-callback-follow-up)
  records the focused open/local check and its scope.

## Earlier linked worktrees

At the initial cutoff 34 other linked worktrees had clean tracked and untracked
source. Most divergent changes had equivalent stable patch IDs in the
integration history. The pairs below identify the inspected candidate tip and
its corresponding integrated tip or bounded resolution; they do not assert
that every later version of the feature is fully verified.

| Candidate worktree suffix | Candidate tip | Integrated tip or disposition |
| --- | --- | --- |
| brand-mark-1115 | `53d9a38d` | `93005e08` |
| client-template-lifecycle-1115 | `d1a46628` | `7b1ebb6e` |
| delivery-security-1115 | `b2d2153d` | `be11a5d7` |
| email-object-events-1115 | `f07e6c21` | `962db71f` |
| env-settings-ar-1115 | `80c3aebf` | `4b194d20` |
| object-email-events-1115b | `1e8220df` | `8bc7bfc6` |
| outbound-contract-1114 | `0c352c03` | `1bc3653c` |
| personalized-email-suppression-1115 | `71bed0aa` | `5756de45` |
| pop3-maildrop-1114 | `b2e5bf9d` | `e844d2b4` |
| postmark-client-1115 | `25fb2813` | `1eb018d6` |
| postmark-outbound-1114 | `2d2a0aaf` | `2b8a79e1` |
| postmark-preview-1115 | `7bc67fa7` | `96728b82` |
| provider-jsonmail-1114 | `9e781e77` | `c553dad3` |
| provider-postmark-1114 | `71cf15ec` | `0ebd5a1a` |
| provider-sms-1114 | `9bd0772d` | `72802b16`; see qualification below |
| provider-smtp-1114 | `ca737d95` | `9dcc87fd` |
| provider-template-1114 | `261af801` | `a43b58a0` |
| quoted-callback-repro-1114 | `715e61c7` | Preserved historical failure; correction `e544d2a5` and later follow-ups |
| recipient-suppression-1115 | `78e2e6bd` | `0bf0d7f5` |
| retention-settings-ar-1115 | `d921c9ae` | `930239d1` |
| sandbox-recapture-1115 | `bdd1dee0` | `f1a73796` |
| scheduled-email-batches-1115 | `fd6bf73f` | `9cbe2486` |
| sendgrid-customargs-1114 | `18c87c68` | `e36cb233` |
| shared-email-suppression-1115 | `89ee967a` | `10885607` |
| sms-declared-media-1115 | `f44b874d` | `109ece98` |
| sms-media-1115 | `d33bedc0` | `e0438452` |
| sms-provider-1115 | `ba0d6370` | `16d4feb0` |
| sms-workflow-1115b | `7af300c0` | `03b355c4` |
| smtp-authz-1114 | `6864f223` | `642a24b2` |
| smtp-drop-1114 | `f4efee1b` | `89bf4554` |
| smtp-email-suppression-1115 | `5d1044da` | `dbf908be` |
| stored-email-resend-1115 | `2b744602` | `c829a557` |
| template-layout-1115 | `7da3b6e7` | `dfe236db` |
| template-workflow-1115 | `03aaa1a7` | `b33fbb5f` |

The SMS candidate has ten non-identical historical patches with same-subject
integration counterparts: seven retain identical added lines, while three were
compared by their implemented behavior. That comparison is not proof of full
provider compatibility. The quoted-callback branch and unattached
`codex/email-recipient-identity-repro-1114` retain obsolete failure
expectations, so they were preserved as evidence rather than applied. The
unattached `codex/email-provider-next-1114` candidate was also preserved;
its older recipient-folding behavior was not integrated over the corrected
local identity rule.

Several worktrees also have ignored generated UI files or dependencies whose
provenance was not established. They remain in place and are not treated as
additional source or as evidence that their associated runtimes were tested.

## Source copies without Git metadata

Three sibling source copies were compared read-only with integration history:

- `layout-migration-check.ZjtF9H`: all 1,493 compared source files are
  represented in history; the inspected migration schema and test match main,
  while the earlier version-list and theme evidence are retained or superseded.
- `mim-devlab-header-candidate.Lwqpbf`: its complete 588-file source tree
  matches historical commit `43ddbee2`.
- `messagepit-dev-ideas-f3r1zlfe`: no unique application implementation was
  identified. Its older documentation deletions were not imported. Four
  executable `dev-*.py` harnesses remain **preserved only**: corresponding
  evidence and later fixtures exist, but executable equivalence was not
  established and these scripts depend on an external `/fixture/smoke` module.
  Two running previews mount this copy and were left alone.

Preserved harness SHA-256 values:

```
4baeb461c9d54ca608388380af690c0e50987a4305cc486b03e4e404c7964b5a  dev-ideas-browser.py
eb63812922675fe64a4e28901c8fe78eebd70bcd3d58949fee840234b799ff58  dev-search-snapshot.py
73d88ccc7cf22e59f04dc80681aefd620196b9d7bcc646defe1c2aecfa66835f  dev-search-snapshot-check.py
9fd98e30eb7fde3197139285fb3a906f3bd54fa13ce481f8231403197d655333  dev-webroot-guide.py
```

If these harnesses are needed later, review their dependencies and portability
before integrating or running them. The comparison does not establish current
runtime behavior or permit replacing live preview contents.
