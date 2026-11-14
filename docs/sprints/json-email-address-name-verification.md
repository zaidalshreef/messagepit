# JSON email address display names

Date: 14 November 2026. Starting candidate: `0328dfe`. Tests use synthetic local captures only.

The JSON email adapter now applies the existing header-value rule consistently to effective sender, To, Cc, Bcc and Reply-To display names. It checks a decoded display name in the email field as well as a separately supplied name, and honors the existing separate-name override. Ordinary Unicode, punctuation and valid encoded names remain supported. Invalid names fail before captures or scheduled work are created; unrelated application metadata is unchanged.

- **FAIL, then PASS:** in standalone, open and local-account modes, control characters in the global sender, To or Cc name were accepted with HTTP 202 and stored. A mixed immediate/scheduled request also created both a capture and queued work. The unchanged focused cases now reject the request before either action.
- **FAIL, then PASS:** encoded control characters embedded in sender, recipient and reply addresses were also accepted. The unchanged expanded cases now reject them; valid Arabic, punctuation and encoded names, authorization isolation, valid retries and scheduling still pass.
- **PASS:** the full local JSON email adapter package, including existing reply-to, sender, substitution, template and scheduling checks.
- **Limits:** this is local request validation, not a claim of complete provider validation or real delivery. Full application regression and deployed behavior remain unverified.
