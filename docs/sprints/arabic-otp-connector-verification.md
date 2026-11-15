# Arabic OTP label connectors

For `رمز الدخول`, `رمز التأكيد`, `رمز المصادقة` and `رمز الأمان`, a
recognized connector is now required before a number is treated as a code.
This prevents a later order or account reference from being selected merely
because it appears near one of those labels. The existing `رمز التحقق` and
English labels retain their previous behavior.

Connectors can contain whitespace other than line breaks, direction-format
characters, and `:`, `：`, `=`, parentheses, square brackets, `،` and the
supported hyphens. They may also contain exactly one of these word sequences:
`هو`, `هي`, `الخاص بك`, `الخاص بك هو`, `الخاص بكم`, `الخاص بكم هو`,
`الخاصة بك`, `الخاصة بك هي`, `الخاصة بكم`, `الخاصة بكم هي`, `المؤقت`,
`المؤقت هو`, `لمرة واحدة`, `لمرة واحدة هو`, `هو التالي`, `هو الآتي`,
`التالي`, `الآتي`, `كالتالي`, `كالآتي`, `هو كالتالي`, or `هو كالآتي`.
An empty word sequence is accepted for a direct label and number. Other
natural phrases are not guaranteed to be recognized.

When a connector is not recognized, a later label is examined independently,
including `following code` in a verification-context email. A detected
alphanumeric candidate, unsupported digit set, or unrecognized same-statement
colon-delimited candidate fails rather than returning a partial code. When an
SMS origin-bound footer exists, an otherwise unrecognized candidate also fails
instead of allowing the footer to hide it. Punctuation and language are
heuristics: this does not prove that any detected number is actually an OTP,
and different wording can be ignored or conservatively rejected.

- **FAIL, then PASS:** `رمز الدخول سيتغير. رقم الطلب 123456` previously
  returned the order number; it now returns no code. A subsequent valid label
  is still found, and conflicting later labels remain ambiguous.
- **FAIL, then PASS:** an unrecognized labeled candidate could initially be
  hidden by a different SMS footer. The rerun returns an unsupported-format or
  unsupported-digit result; a later recognized label still participates in the
  footer comparison. An email-only `following code` label could also initially
  be consumed by a preceding unsupported label; the rerun finds it and still
  rejects conflicting or alphanumeric candidates.
- **PASS:** focused race checks cover natural connector examples, legacy label
  behavior, Arabic digit normalization, fragments and alphanumeric values,
  ambiguity, footer conflicts, direct/correlated scoped API access, revocation,
  and the in-memory notification manager suppressing the unrelated reference.

Tests used synthetic data and temporary SQLite databases in the existing
source-mounted development container. No container was started or restarted,
and no image was built. The notification check does not verify Web Push or
physical-device delivery; those remain deferred. Full Arabic linguistic
coverage and native-language review remain open.
