# SMS status connection guidance

On 15 November 2026, the connection guide was corrected against source `5ffd4c6f2149f105a828b0550f59bbc2e4f7c9b5` plus this UI change. Its previous shared-workspace wording described every HTTP capture as using a bearer credential. The displayed SMS status-event endpoint instead uses HTTP Basic authentication in local-account mode: the username matches the account ID in the request path and the password is an environment-scoped developer credential. In open-workspace mode this endpoint does not require credentials and can select the environment with `X-DevLab-Environment`.

The guide now limits its bearer instruction to the displayed JSON email and SMS examples and webhook capture, and gives the separate status-endpoint instructions for each workspace mode. It contains no credential value and does not claim that a message is delivered.

- **PASS:** `go test ./internal/twilio -run '^TestCreateSMS(RequiresMatchingAccountWhenAuthenticated|AllowsAnonymousModes)$' -count=1` passed using the existing development container, offline Go cache and disposable test databases. These tests cover matching and mismatched accounts, developer and viewer credentials, anonymous open mode, selected environment isolation, and recovery after rejection.
- **PASS:** A synthetic Vue server-render check exercised the changed component and real English/Arabic translations in open and local-account modes with a selected test environment. The router and receiver-settings components were stubbed. The first harness attempt failed because its synthetic document lacked `createElement`; adding that stub allowed the four cases to pass. This is not a browser walkthrough.
- **PASS:** The frontend production build, focused ESLint and Prettier checks, and the Impeccable detector for the changed component passed using existing dependencies.

The existing disposable browser fixture writes screenshots, and no disposable browser workspace was available for this change. A browser walkthrough, physical devices, a full accessibility review and native Arabic review remain unverified. No live preview or application data was changed.
