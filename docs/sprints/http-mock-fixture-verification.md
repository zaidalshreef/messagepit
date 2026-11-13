# Portable API mock fixtures

Status: implemented and locally verified on 13 November 2026. This is one MIM DevLab workflow; it does not complete the developer-platform plan or provide JSON Schema validation.

## Workflow and boundaries

A project viewer can export the selected environment's mock rules as a version 1 JSON fixture. A project developer can import the file into an environment they can write. Rules are added in one transaction; a duplicate method/path, limit or storage failure leaves the destination unchanged. An empty fixture is valid. In open-workspace mode the existing open access rules apply. The legacy standalone inbox has no project mock rules.

Exports contain configured methods, paths, statuses, content types, response bodies and headers. They omit rule and environment IDs, timestamps, credentials and captured requests. Bodies and headers are user-controlled and can contain sensitive data: teams should create synthetic fixtures and protect any file they retain or share. The team owns the fixture file; the target project environment owns its imported rules. No external service is contacted by import or export.

The API accepts a UTF-8 JSON fixture of at most 12 MiB and 100 rules, with an environment total of at most 100. It rejects duplicate or unknown JSON fields, unsupported versions and invalid rules. Rule validation is shared with individual mock creation. At most two fixture operations can run concurrently in a process; excess authorized requests receive 503 and `Retry-After: 1`. A client that loses an import response must refresh the destination before retrying because the transaction may already have committed. See the [API reference](../../server/apiv1/swagger-config.yml) and [README](../../README.md#project-api-mocks).

## Verification

- **Initial failure retained:** `TestHTTPMockFixtureRoundTrip` returned HTTP 405 in both open and local-account modes before the route existed.
- **PASS:** focused real-SQLite and race tests covered separate environments, viewer/developer access, export/import fidelity, repeated response headers, capture, malformed Unicode and JSON, 100-rule limits, transaction rollback, concurrent duplicate imports, credential revocation during a transaction, saturated capacity and recovery.
- **PASS:** an export of 100 synthetic rules with near-maximum paths, response bodies and headers exceeded 8 MiB and round-tripped below the 12 MiB import limit. Scoped OpenAPI source and published documentation agree and register the documented routes.
- **PASS:** Chromium in disposable source-mounted open and local-account containers downloaded the fixture, imported it into another project, invoked a matching response, verified repeated headers and the capture, and checked conflict rollback, invalid UTF-8, a failed network request and retry. A viewer could export but not import and could not export another project's rules. English desktop and Arabic/dark at 320 CSS pixels were exercised; screenshots and automated checks do not replace assistive-technology, native-language or physical-device review. The expected rejected requests appeared in the browser console.
- **PASS:** the full local Go test suite and Go vet. Frontend lint and a host frontend build passed. The first Linux-container frontend build failed because its mounted dependencies contained the macOS esbuild binary; the host rerun required the existing dependency tree to be resolved from its actual location. These setup failures were retained in local evidence. The build emitted the existing `ical.js` package export-order warning.
- **PASS:** the source-mounted local preview restarted and returned readiness. Its database schema and contents matched across 23 tables in integrity-checked snapshots before and after restart, and the served frontend matched the locally built assets. No synthetic test dataset was added to that preview.

## Contract-testing assessment

Fixtures make mock responses reproducible, and the existing scoped webhook JSON-value assertion can check captured requests. That assertion does not evaluate JSON Schema. A future schema integration must establish a supported schema version, exact-number semantics, controlled references, resource and execution limits, cancellation, scoped access and redacted errors before accepting untrusted schemas. Automatic remote schema fetching is not part of this feature. The broader schema and contract-testing assessment remains open under M8.2.
