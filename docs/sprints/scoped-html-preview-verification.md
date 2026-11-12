# Scoped email preview and mobile inspection

Date: 12 November 2026. Starting candidate: `811ddbf` plus this change.

## Design reference

[Mailtrap's template inspector](https://docs.mailtrap.io/email-sandbox/testing/email-template) opens a rendered message and provides text and HTML inspection, as well as device-size controls and more detailed compatibility analysis. At this checkpoint MIM DevLab offered the first three views in its project inbox. The later [width-preview follow-up](mailtrap-width-preview-verification.md) adds selectable browser widths; richer compatibility reports remain open.

Captured HTML is sanitized in a separate DOMPurify instance and displayed in an opaque-origin sandboxed iframe with its own restrictive content policy. This follows the isolation concerns described in [MDN's `srcdoc` guidance](https://developer.mozilla.org/en-US/docs/Web/API/HTMLIFrameElement/srcdoc). At this checkpoint inline styles and `data:` images were supported; remote resources, `cid:` images, links, forms, scripts and nested frames were not. A later [CID preview follow-up](scoped-cid-preview-verification.md) adds selected embedded images. The legacy preview has different behavior and remains unchanged.

## Local evidence

- **Baseline gap:** The scoped inbox displayed the HTML body as text and could not show its rendered layout. For HTML-only messages the parser also generated a text body, which the interface did not distinguish from an authored plain-text alternative.
- **FAIL then PASS:** A new scoped API test initially failed because text provenance was absent. The scoped detail response now reports `TextIsGenerated`; selected HTML-only, text-and-HTML, text-only and empty-text cases pass. An ungranted principal received 404 without the body or provenance field, and the legacy message JSON did not gain the field.
- **PASS:** Chromium opened synthetic multipart email in the isolated preview. Its origin was opaque, its parent document was inaccessible, active elements, event handlers and navigable links were absent, and inline styling remained visible. The source view displayed the original HTML as text, and plain-text and generated-text labeling worked.
- **PASS:** A loopback tracker received no requests during selected external image, CSS background, stylesheet, import, font, iframe, object, form and script probes. A subsequent control request reached the tracker. Expected Content Security Policy violations appeared in the browser console for the blocked synthetic resources. A separate test-only removal of the parent page's policy also produced no tracker request for the selected synthetic payload; it did not change application configuration.
- **PASS:** An embedded one-pixel data image rendered; a plain-only message remained readable; HTML exceeding the limit of one million UTF-16 code units showed a warning without an iframe. The original HTML and raw download remain available.
- **PASS:** In a 320-pixel Chromium viewport, selecting a capture brought its detail into view and moved focus there; the return control restored focus to the selected list item. Arabic/RTL and dark appearance had no horizontal document overflow, and the iframe had a localized title.
- **PASS:** `npm run lint`, `npm run build`, focused scoped access/provenance tests, and `go test ./... -count=1` completed locally. Go tests used an isolated container with no inherited preview database. No application image was rebuilt.

The first browser fixture accidentally used an invalid plain-text MIME subtype and a later assertion read the next message before its request completed. Those test-fixture failures were corrected before the passing run; they were not product passes. These checks cover selected Chromium cases, not a full browser, assistive-technology, CSS, MIME or security audit.

## Repeat the browser check

Use a fresh, isolated open-workspace instance on loopback; the seeder adds synthetic messages and should not target an existing workspace. With HTTP on port `8033` and SMTP on `1033`:

```sh
python3 scripts/fixtures/scoped-html-preview-seed.py --smtp-port 1033
playwright-cli -s=html-preview open http://127.0.0.1:8033/
playwright-cli -s=html-preview run-code --filename scripts/fixtures/scoped-html-preview.browser.js
playwright-cli -s=html-preview close
```

The seeder references a synthetic loopback tracker on port `18999` by default. To verify network blocking independently, run a logging HTTP server serving an empty directory at that port, check a control request reaches it, then confirm the browser run adds no requests. The script expects a fresh browser session in English and an otherwise empty synthetic workspace.
