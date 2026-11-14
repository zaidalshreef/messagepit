# Array loops in shared email templates

**Status: implemented with focused local checks.** Owner: messaging. Starting candidate: `42256ae`. Full regression and release acceptance remain unverified.

Developers need to preview and capture order receipts, notifications and other messages containing lists using the existing shared email-template workflow. Support the explicit `{{#each items}}...{{/each}}` form for JSON arrays in subject, text and HTML, including nested loops and dotted array paths. Inside a loop, existing Mustache variables and `{{.}}` work as before. Missing and null arrays render no iterations; a present non-array fails instead of silently producing a different message. Existing `{{#items}}` and `{{#each}}` sections retain their behavior.

Keep one renderer for draft preview, saved templates and supported application clients. Preserve existing local accounts, environment boundaries, HTML escaping, raw-value behavior, header validation and input, nesting, work and output limits. Explicit loops may not execute external code or load partials. Unsupported loop constructs, including parent paths and `else if`, must fail clearly; support for other template-language features remains open. No real email is delivered.

This selected array form is documented by [Postmark](https://postmarkapp.com/support/article/1077-template-syntax) and is also part of [SendGrid's template language](https://www.twilio.com/docs/sendgrid/for-developers/sending-email/using-handlebars). The local renderer does not claim full compatibility with either language.

Acceptance requires failure-first renderer tests, nested and empty arrays, Unicode and escaping, non-array and unsupported syntax errors, existing-section regression, resource limits, real local preview and application-client capture, environment and role denial, and documentation of the supported syntax. Retain the original failures and focused reruns. Exercise the existing workspace in a browser using synthetic data and preserve independent broader provider and redesign tasks.

## Local evidence

- Initial renderer tests failed because explicit loops were rejected. The same tests now pass for nested lists, missing and null lists, scoped lookup, Unicode, HTML escaping, invalid data, inactive branches and rendering limits. Existing ordinary `{{#each}}` sections retain their behavior. The prior test that classified explicit `each` as unsupported was changed to keep checking an actually unsupported helper.
- Race-enabled renderer, template API and two email-client handler tests passed. The API checks cover saved preview, invalid-data recovery, viewer denial and cross-environment isolation. Both selected clients reject a non-array without partial capture.
- Official Postmark Node SDK 5.1.1 and SendGrid Node SDK 8.1.6 exercised synthetic captures in isolated open and local-account workspaces. Both rendered list content and rejected invalid data, wrong environments and viewer credentials; no real email was sent. The local synthetic service credentials produced the expected SDK-format warnings.
- Chromium exercised the editor, saved template, escaping, invalid-data recovery, viewer access and cross-project denial in both workspace modes. English desktop and Arabic dark 320px layouts passed. The first fixture mistakenly parsed a plain-text 404 as JSON; a second used an exact-text locator on a paragraph containing an example. Both fixture errors and the passing rerun were retained. The deliberate invalid preview produced an expected HTTP 400 console entry.
- Frontend lint/build, shellcheck, fixture syntax and Go formatting passed. [Package research](component-reuse-research.md) records why this change reuses the existing bounded renderer and why a separate candidate was not adopted without further compatibility and resource checks.
- The local preview was refreshed after an empty pending-work check and an integrity-checked private backup. Its schema and contents of 28 tables were unchanged, and it served the updated UI assets.
- The broad Go regression run was stopped at the user's request after the main server package completed. The remaining packages and the chained `go vet` did not finish in this run. The focused tests above passed; the full suite and release-wide acceptance are not claimed.

## Empty-list fallback follow-up

Explicit array loops now accept an optional `{{else}}` branch for empty, missing or null arrays. A present non-array still fails. Fallback content uses the enclosing context and supports nested loops; an inactive fallback does not validate its nested data. The existing ordinary `{{#each}}` section and `{{else}}` variable outside an explicit loop retain their behavior. This follows the documented [array helper form](https://handlebarsjs.com/guide/builtin-helpers.html#each) without claiming the rest of the language.

- The new renderer checks first failed because `{{else}}` was unsupported, then passed with nested scopes, escaping, invalid syntax and bounded output checks.
- Focused Go tests passed for the renderer, saved-template preview and both local email capture adapters, including empty and populated lists, invalid data, role checks and environment isolation. The component lint, isolated frontend build and OpenAPI YAML parse also passed.
- The running shared preview was not restarted and still serves its previously compiled version. No new browser, full regression, deployed-client or external-delivery check was performed for this follow-up.

## Current-item follow-up

In an explicit array loop, `{{this}}` now refers to the current context, just as `{{.}}` does. Escaped, triple-brace and ampersand forms use the existing text/HTML escaping rules. A nested `{{#each this}}` can iterate a current item that is itself an array; missing and null arrays remain empty and a present non-array fails. In a nested section or an empty-loop fallback, `this` follows the existing current context. Outside explicit loops, a variable or section named `this` retains its previous meaning. The editor's list example uses the new spelling. This covers the current-item form documented by [Handlebars](https://handlebarsjs.com/guide/builtin-helpers.html#each); it is not full Handlebars compatibility.

- **FAIL, then PASS:** current-item and nested-array templates were rejected on the starting candidate. Focused renderer tests now pass for nested arrays and fallback, text and HTML escaping, raw values, Unicode, legacy `this` variables, invalid input and output-limit recovery.
- **PASS:** existing template preview and two local email API capture tests now exercise `{{this}}` with scoped access, invalid data and recovery. These use synthetic data and do not send email.
- **PASS:** focused editor-component lint and an isolated frontend build. Browser interaction, physical devices, other template syntax, full regression and deployed clients remain unverified. The running preview was not restarted.

## Current-item property follow-up

Inside an explicit loop, `{{this.name}}` and nested object paths resolve from the current context only. If that property is missing, it remains empty even when a parent has the same name; ordinary unqualified names retain the existing parent fallback. A current array property can be iterated using `{{#each this.items}}`; missing and null arrays are empty, while a present non-array fails. Nested sections use their own current context and the renderer's existing section semantics. The feature also supports HTML escaping and the existing raw forms. Outside explicit loops, existing variables such as `{{this.name}}` continue to refer to a model field named `this`.

- **FAIL, then PASS:** focused tests first rejected the current-property syntax. They now cover missing and shadowed properties, nested arrays and sections, UTF-8, HTML escaping, raw output, application keys that collide with the internal context helper, existing object and number rendering, limits and recovery.
- **PASS:** saved-template preview and both selected local email API capture handlers exercise object properties using synthetic scoped data. These checks cover selected environment and credential failures; no email is delivered.
- **PASS:** focused editor lint and an isolated frontend build. The existing bounded Mustache renderer remains in use. Browser interaction, the full regression, physical devices, deployed clients and other template languages remain unverified. The running preview was not restarted.

## Array index follow-up

`{{@index}}` prints the zero-based position of an item inside an explicit array loop, as in the [Handlebars helper contract](https://handlebarsjs.com/api-reference/data-variables.html#index). Nested loops use the innermost index; after a nested loop ends, the enclosing index is available again. An empty nested loop's `else` branch uses the enclosing index, or an empty value when there is no enclosing loop. Escaped and raw interpolation are supported. The existing context lookup, whitespace, `this` behavior and input, work and output bounds are retained.

- **FAIL, then PASS:** focused renderer tests first rejected `@index`. They now cover nested loops, empty branches, primitive items, escaping, model-key collisions, preserved standalone whitespace, invalid inputs, maximum array and section depth, excessive work and output-limit recovery.
- **PASS:** saved-template preview and both local email capture handlers render synthetic indexed data and continue to enforce their selected environment and credential checks. No email is delivered.
- Browser interaction, the full regression, deployed clients and physical-device checks were not run. The running preview was not restarted.

The selected syntax covers arrays only. Parent-index paths such as `{{@../index}}`, index-based sections, `else if`, other helpers and full provider template-language compatibility remain unsupported. No external delivery, physical-device, multi-instance or deployed-application acceptance is implied.
