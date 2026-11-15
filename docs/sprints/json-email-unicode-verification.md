# JSON email Unicode validation

The JSON email endpoint now rejects invalid UTF-8 and unpaired Unicode surrogate escapes anywhere in a request before decoding, capture, scheduling or validation-only success. This includes fields otherwise ignored by the local adapter. Authentication and the existing compressed and decoded JSON body limits still apply before this validation. Go's [`encoding/json` documentation](https://pkg.go.dev/encoding/json#Unmarshal) explains why a separate check is needed: its decoder replaces malformed string data with a replacement character. DevLab reuses the Unicode check already used by its other JSON email adapter.

- **FAIL, then PASS:** synthetic requests containing an unpaired high or low surrogate, a mismatched pair, or invalid UTF-8 originally returned HTTP 202 or validation-only HTTP 200. They created captures or queued work in standalone, open and local-account modes. The same cases now return HTTP 400 without captures or scheduled work, including invalid data in a later personalization, attachment filename, metadata key, ignored field and gzip body.
- **PASS:** in all three modes, valid Arabic text, a supplementary character represented by a surrogate pair, a literal escaped backslash sequence and an explicit replacement character survive an ordinary capture and attachment inspection. Compressed validation-only succeeds without capture; an ordinary retry and a scheduled retry both succeed. The local-account check rejects a viewer credential and the other environment stays empty.
- **PASS:** the race-enabled focused run also covers existing gzip, validation-only, scheduling, malformed JSON and duplicate-field paths. Tests use temporary SQLite databases in the existing development container; no existing workspace data, application image or container configuration was changed.

```sh
go test -race -count=1 -run '^(TestJSONEmailRejectsInvalidUnicodeBeforeCapture|TestUnicodeFoldedDuplicateRequestFieldsAreRejected|TestNestedTypedFieldsRejectAmbiguousDuplicates|TestGzipMailSend|TestGzipMailSendSchedulingAndValidation|TestValidationOnlyEmail|TestValidationOnlyHeader|TestScheduledJSONMixedPersonalizations|TestCreateMessage_MalformedJSON_Returns400|TestCreateMessage_ValidRequest_Returns202)$' ./internal/sendgrid
```

These are focused in-process handler checks. An official SDK was not exercised for this change, and they do not establish complete client or provider compatibility. Existing captures are not rewritten or recovered. No email was delivered externally.
