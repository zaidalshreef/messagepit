# Scoped CID image preview

Date: 12 November 2026. Starting candidate: `c474607` plus this change.

## Behavior and boundaries

The scoped email preview resolves unique `cid:` references on `<img src>` elements to parts of the selected message. It decodes percent escapes as described by [RFC 2392](https://datatracker.ietf.org/doc/html/rfc2392.html); distinct parts sharing a content ID are treated as ambiguous. The original HTML remains available as source. Other CID locations, SVG and animated WebP are not rendered, although the original parts remain downloadable.

The browser requests only referenced parts through a same-origin environment and message endpoint, then places supported image data in the existing opaque-origin sandbox. External resources remain blocked. The endpoint checks the image's actual type, encoded size and declared canvas, verifies static WebP frame dimensions, and rechecks access before sending bytes. Each preview attempts no more than 16 parts, 2 MiB per part and 5 MiB total, with a 10-second deadline. A 20-million-pixel declared canvas cap does not bound all frames or the memory used by every browser decoder.

## Local evidence

- **FAIL, then PASS — rendering:** The initial Chromium fixture found CID images were downloadable but absent from preview. An intermediate version fetched an image and updated the iframe attribute, yet Chromium continued displaying its previous frame. The rerun rendered the image in the opaque sandbox after the frame was refreshed.
- **FAIL, then PASS — malformed WebP:** A static frame with an animation flag was initially accepted by the preview type check. The focused rerun rejects this and animation chunks following a static frame, while selected valid static WebP fixtures remain accepted. The failing condition was reproduced with a test-only Go source overlay and the same test passed against the final code.
- **PASS:** Synthetic MIME cases cover percent-encoded and repeated references, duplicate and missing IDs, an SVG disguised as PNG, oversized and unused parts, denied responses, cancellation, stale responses and a timed-out request. Only selected referenced image parts were requested; original HTML source remained unchanged. A loopback tracker received no requests during the browser checks, and a control request reached it.
- **PASS:** An authenticated local viewer rendered an authorized image. A different project's image returned 404, as did an authorized image whose grant was revoked while its request was pending. Go tests also exercise scoped reads with grant, account, session, service-token and ownership changes.
- **PASS:** Frontend lint and build, CID loader unit tests, focused image and scoped-access Go tests, the full Go suite, and selected Chromium email-details, HTML-preview and CID workflows ran locally. The HTML and details workflows include a 320-pixel Arabic/RTL dark view. No application image was rebuilt.

These checks cover selected MIME, image and Chromium cases; they are not a full browser, accessibility, email-client compatibility or security audit. Actual mobile devices and other browsers remain unverified.

## Repeated part representation follow-up

The capture parser may expose one MIME part in both the attachment and inline lists. The preview now treats repeated entries with the same valid part ID and size as one candidate, so a single embedded file remains viewable. Different part IDs or inconsistent sizes for the same content ID remain ambiguous and are not fetched. Scoped same-origin URLs, byte budgets, raster checks and cancellation are unchanged.

- **FAIL, then PASS:** the loader initially rejected two representations of the same part. Its focused Node checks now cover that case, genuinely distinct parts sharing a content ID, inconsistent sizes, invalid IDs, resource limits, denied requests and cancellation.
- **PASS:** focused ESLint and Prettier checks and an isolated frontend build using existing local dependencies. The first dependency cache was incomplete; the checks passed using the existing complete cache. Browser interaction, full regression and deployed-client checks were not run, and the shared preview was not restarted.

## Repeat the browser checks

Use a fresh, isolated open-workspace instance on loopback; both seeders add synthetic data and must not target an existing workspace. For HTTP on `8036` and SMTP on `1036`:

```sh
python3 scripts/fixtures/scoped-html-preview-seed.py --smtp-port 1036
python3 scripts/fixtures/scoped-cid-cases-seed.py --smtp-port 1036
playwright-cli -s=cid-preview open http://127.0.0.1:8036/
playwright-cli -s=cid-preview run-code --filename scripts/fixtures/scoped-cid-preview.browser.js
playwright-cli -s=cid-preview close
node --test scripts/fixtures/scoped-cid-images.test.js
```

The HTML seeder uses a synthetic loopback tracker on port `18999`; run a separate logging HTTP server there and verify both a control request and the absence of requests from preview content. The local-auth browser fixture requires a separate empty database and the synthetic administrator password in `scoped-cid-auth-seed.py`; its test revokes a synthetic project grant. Use it only with an isolated local instance.
