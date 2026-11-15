# Embedded addresses in email inspection

The existing scoped **Web addresses** view now detects HTTP(S) candidates in
`img` and `source` `srcset`, `link` `imagesrcset`, common HTML background
attributes, and embedded CSS `url()` values in `<style>` elements and `style`
attributes. The same view and API are used; addresses are displayed as text and
are never contacted. Existing 1 MiB per-body and 200-distinct-address limits
still apply. An unparseable embedded CSS source also sets the existing
incomplete-scan flag. CSS scanning reuses the existing Gorilla CSS tokenizer.

Responsive sources can contain commas in URLs, including data URLs; candidate
boundaries follow the [HTML srcset parsing model](https://html.spec.whatwg.org/multipage/images.html#parsing-a-srcset-attribute).
CSS URL escapes are decoded for detected values. The inspection does not
select which responsive candidate an email client uses, validate every
descriptor or all CSS, resolve relative URLs, inspect remote stylesheets,
extract CSS string-form `@import` values, or establish that an email client
would load a detected URL. The preview remains separately sandboxed and does
not gain access to external resources. Extracted addresses can contain tokens
or other sensitive message content.

- **FAIL, then PASS:** responsive images and embedded CSS originally produced
  no detected addresses. Focused checks now cover multiple candidates, commas,
  data URLs, Arabic and IPv6 addresses, background attributes, quoted and
  unquoted CSS values, escaped characters, duplicate URLs, comments and
  strings, malformed sources and the existing result limit.
- **PASS:** a scoped API fixture checked both new source kinds, no-store,
  cross-project and mismatched-record denial, and revoked-access denial.
  Local test receivers confirmed that inspection sent no HTTP requests.
- **PASS:** the new extraction/API tests and existing address, Unicode,
  no-network, limit and legacy-checker tests passed with the race detector.

These checks used temporary SQLite fixtures and the existing development
container. No image was built and no service was restarted. Other MIME/CSS
forms, real clients and the wider M3.2 acceptance remain unverified.
