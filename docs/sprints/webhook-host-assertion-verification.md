# Scoped webhook Host checks

The header check uses an explicitly stored literal `Host` first. If none was stored, it checks the effective request authority recorded by the HTTP listener. Go exposes this as `r.Host`: it can originate from HTTP/2 authority or an absolute request target, so it is not a claim about exact wire bytes. An older capture with neither value returns HTTP 422 rather than a false `missing` result. Presence and exact comparisons retain the existing header-check rules; values are not returned in the result.

- **FAIL, then PASS:** The scoped API fixture initially reported the recorded authority as missing and returned HTTP 200 for an old capture whose host was unknown. After the correction, race-enabled checks passed for presence, mixed-case names, exact and mismatched values, unknown legacy captures, a literal legacy Host, invalid stored authority, project isolation and the existing restricted-header and service-token cases.
- **PASS:** A bounded storage read checked the authority at and above its byte limit, plus missing and canceled reads. Existing listener tests separately exercise capturing an authority with a port. OpenAPI consistency and the synthetic capture-access regression also passed.

All data was synthetic and tests used temporary SQLite databases in the existing development environment. The handler reads bounded metadata and rechecks access before returning. An authority may contain sensitive data, but the assertion returns only its result. Fresh browser, HTTP/2 client and rqlite checks were not run for this increment.
