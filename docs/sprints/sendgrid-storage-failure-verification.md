# Standalone SendGrid storage failure

Date: 13 November 2026. Starting candidate: `014bcc3` plus this change. All data and endpoints were synthetic and local.

- **FAIL, then PASS:** Injecting a SQLite write failure made standalone SendGrid return HTTP 202 despite a missing capture. When the second recipient failed, it also continued and stored the third. It now returns a JSON HTTP 500 without storage details, stops processing the batch and accepts a later valid request. The focused test covers a failure on the first and on the second recipient. A test-fixture integer type initially failed compilation and was corrected before reproducing the behavior.
- **PASS, with fixture correction:** A source-mounted standalone listener and local HTTP request exercised the second-recipient failure and subsequent recovery. The first server launch rejected an empty SMTP bind and was retried with an internal loopback bind. In an initial fault-injection attempt from the host, the app API reported an earlier capture that a separate SQLite connection did not see. The scenario was rerun in the application container with a fresh disposable database and WAL disabled; it passed. This is not evidence for every WAL/filesystem combination or rqlite failure.
- **PASS:** The complete Go suite, `go vet` and focused SendGrid race test passed using Go 1.25.14. No application image was rebuilt.
- **PASS:** After a protected SQLite online backup, the development preview restarted, returned HTTP 200 and retained identical rows in all 22 tables. In-memory sessions and pending notifications are reset by the restart.

Standalone recipients are still stored separately. If a later recipient fails, earlier captures remain; retrying the entire request can duplicate them. Scoped workspace batches have separate [atomicity checks](sendgrid-batch-atomicity-verification.md). Other standalone storage errors and callback effects remain open.
