# Email callback-policy cancellation

Date: 14 November 2026. A storage regression run encountered an existing cancellation defect while testing a separate template-identity change.

When a scoped email capture waits for the managed callback-policy lookup and its context is canceled, the lookup now returns the cancellation or deadline error. Other policy errors still return the existing generic unavailable error and do not permit capture.

- **FAIL:** `TestServiceEmailBatchCancellationWhileWaitingForDatabase` expected `context.Canceled` but received `ErrEmailCallbackUnavailable` in the full storage-package run. The same test failed alone and on an archived clean `2485374` baseline without the template-identity migration.
- **PASS:** after propagating the context error, the unchanged original test passed alone with its original acceptance criteria. Focused canceled/deadline cases and existing malformed-policy failure and recovery tests also passed.
- **Not established:** the original full storage-package run remains a failure; a complete package rerun and application regression are separate checks.
