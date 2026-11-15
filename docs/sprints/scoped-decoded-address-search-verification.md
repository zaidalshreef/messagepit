# Scoped decoded address search verification

## Behavior

Scoped SQLite email searches now compare the decoded `Name` and `Address` values for `from`, `to`, `cc`, `bcc`, `reply-to`, and `addressed`. This lets equivalent JSON escapes match the displayed values and avoids matching the JSON property names themselves. The existing search-term normalization, literal `%`, `_`, and backslash handling, and SQLite LIKE case behavior remain in effect: ASCII case is folded, while non-ASCII case is preserved. Standalone search retains its earlier behavior.

Missing and null address fields, including null recipient entries, remain valid. Legacy metadata with a JSON null root also remains valid; SQL NULL, non-JSON input, and other non-object roots fail closed. ASCII mixed-case JSON keys are recognized; duplicate address object properties use the last non-null string value. Ambiguous duplicate top-level address fields and invalid shapes or value types in a searched field fail closed rather than silently hiding damaged data. The `addressed` filter checks all its fields for these errors before matching. A malformed row belonging to another environment does not break the scoped search. This validation covers the fields being searched; it is not a general legacy JSON normalization or database integrity audit. Non-ASCII variants of JSON property names are not claimed as normalized.

## Focused evidence

On base `d09ac98f`, the original `TestScopedAddressSearchDecodesStoredValues` failed: searching `from:"Élodie & Co"` returned zero matching rows and its negative returned both rows. The same test passes with decoded-value matching. An intermediate `addressed` test also exposed that an invalid field could be masked by another matching field; the same `TestScopedAddressSearchRejectsMalformedLegacyData` passed after validating all fields before the match. A synthetic MIME fixture containing a raw backslash did not produce the intended recipient metadata; the test fixture was corrected to seed valid stored JSON metadata before the passing rerun.

The following focused race run passed using temporary SQLite databases in the existing source-mounted development container (storage 10.381s; API 9.886s):

```sh
docker exec -w /src/node_modules/.codex-dev-worktrees/m4-webhook-fidelity-1115 mim-devlab-example-workspace-1115 \
  env -i PATH=/usr/local/go/bin:/usr/bin:/bin GOPROXY=off GOSUMDB=off \
  GOCACHE=/root/.cache/go-build GOMODCACHE=/tmp/devlab-m4-go-mod GOFLAGS=-buildvcs=false \
  go test -race ./internal/storage ./server/apiv1 \
  -run '^(TestScopedAddressSearchDecodesStoredValues|TestScopedAddressSearchRejectsMalformedLegacyData|TestStandaloneAddressSearchKeepsLegacyBehavior|TestScopedUnicodeAddressFiltersPreserveInputCase|TestScopedSearchTreatsTextLiterally|TestStandaloneSearchPreservesWildcardBehavior|TestScopedDecodedAddressSearchCursor|TestScopedUnicodeAddressFilterCursorPages|TestScopedListsAndSearchRejectUnreadableRows|TestRepeatedRecipientHeadersInspection)$' \
  -count=1 -v
```

The tests cover positive and negative matches across all address filters, escaped Unicode and slash/backslash, literal wildcard characters, malformed and ambiguous metadata, environment isolation, standalone compatibility, and API cursor paging. On integrated source `7e0103d7`, the focused race rerun also passed `TestScopedArabicTextWithEmailFiltersAcrossCursorPages`, `TestScopedUnicodeAddressFilterCursorPages` and `TestScopedDecodedAddressSearchCursor`, together with the selected decoded-address storage checks. The SQLite storage tests took 5.711 seconds and the API tests took 14.612 seconds.

On follow-up base `e0722704`, `TestScopedAddressSearchRejectsMalformedLegacyData` initially failed for positive `from`, `to`, and `addressed` searches against numeric, string, and array metadata roots: each returned an empty result without an error. The same test passed after adding the scoped root-type guard. It also verifies negative filters, legacy null roots, and invalid roots in another environment. A subsequent race run passed the malformed-data, decoded-value, and standalone-compatibility tests (4.386s). The focused commands, using the same offline container environment above, were:

```sh
go test ./internal/storage -run '^TestScopedAddressSearchRejectsMalformedLegacyData$' -count=1 -v
go test -race ./internal/storage -run '^(TestScopedAddressSearchRejectsMalformedLegacyData|TestScopedAddressSearchDecodesStoredValues|TestStandaloneAddressSearchKeepsLegacyBehavior)$' -count=1 -v
```

On follow-up base `4f6cb33b`, the same malformed-data test initially returned empty results without errors for positive filters over SQL NULL metadata. After adding that guard, it passed. A subsequent JSON5 reproducer also returned empty results without errors for both a positive and a negative filter; the same test passed after requiring valid JSON. The final race run of the three selected tests passed (4.529s), including SQL NULL and JSON5 in another environment, and JSON text null compatibility. Commands and the offline container environment are those immediately above.

Live rqlite, a browser, full-suite and load verification were not run. Workspace-scoped search uses SQLite; standalone/rqlite search was not changed by this fix, and the standalone regression was verified only with SQLite. Decoded address filtering adds JSON traversal and has not been benchmarked for large mailboxes.
