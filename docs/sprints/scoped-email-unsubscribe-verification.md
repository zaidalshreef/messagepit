# Scoped email unsubscribe information

The project inbox now presents the unsubscribe summary already returned with
an authorized email detail. A collapsed disclosure shows the first
`List-Unsubscribe` header, addresses recognized by the existing parser and,
when present, the `List-Unsubscribe-Post` value. Values are escaped text, not
links or actions; opening the disclosure does not contact a destination. The
standalone inbox already has its own display of this information.

A parser error or malformed result is labeled incomplete. The disclosure
shows at most two parsed addresses and limits each displayed value to 2,048
characters, with a notice when shortened. The existing parser only summarizes
the first header and accepts a limited set of address forms. The post-header
value is shown as supplied: this feature does not validate one-click behavior,
DKIM, delivery or whether any destination works. [RFC 8058](https://www.rfc-editor.org/rfc/rfc8058.html#section-3) specifies additional requirements for one-click behavior that this summary does not check. The existing **Headers** view
and raw download provide the original message. No new API, storage schema,
external request or authentication mode was added.

Focused checks used synthetic messages and isolated temporary data:

- A local-account viewer could read the selected environment's valid and
  malformed summaries. Cross-environment records and a revoked viewer returned
  404 without exposing the address. A local synthetic receiver observed no
  request. The existing email-detail in-flight grant-removal check also passed.
- An isolated headless Chrome component fixture checked a missing header,
  parsed values, incomplete and malformed results, inert hostile strings,
  truncation, focus and disclosure activation, and switching messages. It
  checked English in light mode and Arabic/RTL in dark mode with a narrow
  container and measured the disclosure's text contrast. No screenshots were
  taken. This component fixture does not replace a full browser walkthrough
  of the application or other devices and browsers.
- Focused frontend ESLint and Prettier checks and the frontend build passed.
  The first lint and build attempts failed because a symlinked dependency
  cache was not named `node_modules` at its real path. Copying that existing
  cache into this isolated worktree resolved the issue; the original commands
  passed on rerun. An early browser-fixture rerun inherited its previous Arabic
  locale and failed an English assertion; the fixture now resets language and
  theme at startup, and the same check passed afterward.

To repeat the component check after installing the existing frontend
requirements and building the frontend:

```sh
npm run build
DEVLAB_CHROME=/path/to/chrome node scripts/verify-email-unsubscribe.mjs
```

The Go checks ran with the existing offline development image and module cache.
No full regression or deployed application was tested, and the shared preview
was not restarted.
