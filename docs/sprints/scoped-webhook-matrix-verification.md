# Scoped webhook listener matrix

Starting candidate: `5e32839c`, plus `server/scoped_webhook_matrix_test.go`. All traffic, accounts, credentials and bodies were synthetic. The test used two real loopback HTTP servers, the real local service-token middleware and listener, and an isolated temporary SQLite database in the existing source-mounted development container.

- **PASS:** Seven requests were split across two project environments: POST JSON, PUT XML, PATCH form data, DELETE HTML, ordinary OPTIONS with invalid UTF-8 and a NUL before a text marker, and empty-body GET and HEAD. Each retained its method, path, query, content type and allowed header; downloads preserved the original bytes.
- **PASS:** The project inbox's cursor-style API searches found each request by method, path and allowed header, and by body marker where present. The other environment did not match. A viewer for the other environment received 404 for the record and its body, including when requesting the record under their own environment.
- **PASS:** Missing, invalid and viewer credentials could not capture; the rejected marker was absent from both environments. Captured cookie and proxy credentials were absent from details and searches. The detail response returned HTML-like body and header values as escaped JSON, while the body download was an attachment with `nosniff`.

The initial version of this new test passed. After extending it to cover cursor-style search and rejected/restricted-data searches, its rerun passed. A final rerun after tightening the result-count assertions and removing a potentially random search collision also passed. No product behavior was changed.

```sh
go test -race ./server -run '^TestScopedWebhookListenerMatrix$' -count=1 -v
```

The final run passed all seven cases in 2.425 seconds. It used `GOPROXY=off`, `GOSUMDB=off`, the existing Go module cache, and `GOFLAGS=-buildvcs=false` inside the already-running development container.

For the rest of M4.3, earlier [browser inspection](webhook-inspection-verification.md) checked an HTML-like body without execution and [browser capture checks](webhook-cors-capture-verification.md) checked cross-project denial. The current method, path, body and header display still uses Vue text interpolation; assertion controls and target metadata were added after those browser checks. This matrix verifies escaped API JSON, not browser rendering. **No fresh browser run was made on this candidate**, including for the newer authority and escaped-path display.

Shared project mode requires SQLite. Standalone rqlite migration and decoded-body search remain unverified as described in [target fidelity](webhook-target-fidelity-verification.md). These checks cover the stated varied-method/content-type and cross-environment samples, not every client, content type, browser, proxy, remote transport or load condition.
