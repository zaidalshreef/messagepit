# Reuse and package research

Reviewed 14 November 2026 for the user's request to use established components and packages. For each selected workflow, check the current code and maintained open-source or standard-library options first. Compare actual requirements, maintenance, license, security, accessibility, internationalization, operational cost and compatibility; select one implementation and retain tested local behavior. Do not add a dependency solely because it exists or rebuild an equivalent capability without a concrete reason. Any future AI work should use approved existing models and services where suitable rather than assume a new model must be trained.

## Workspace UI

The current application uses Vue 3 and Bootstrap; it is not a React application. [shadcn-vue](https://www.shadcn-vue.com/docs/introduction) provides editable Vue components, and [Reka UI](https://reka-ui.com/docs/overview/introduction) provides composable Vue primitives. Their [RTL guidance](https://www.shadcn-vue.com/docs/rtl) and the [WAI-ARIA patterns](https://www.w3.org/WAI/ARIA/apg/patterns/) are relevant to the requested later redesign. Evaluate these first for actual navigation, forms, dialogs and tables; select and test compatible versions, license, keyboard behavior, Arabic/RTL, both themes and mobile layouts before adoption. The existing build uses esbuild and Bootstrap, so Tailwind, component dependencies and migration effects need a concrete local trial. Neither library has been installed or accepted by this research; do not introduce a React runtime just to obtain React components.

## Shared email template renderer

The current code already uses `github.com/cbroglie/mustache` v1.4.2 for parsing and rendering. The new array-loop syntax is an adapter over that renderer, not a separate engine. It must retain the existing output writer, model and work bounds, HTML escaping and existing Mustache section behavior.

An isolated synthetic comparison downloaded `github.com/chaz8081/hbs/v4` v4.0.0 into a separate temporary module and executed it with networking disabled. It rendered a simple explicit loop and a sampled nested scope, but escaped a value in plain text where the existing DevLab contract intentionally preserves plain text. Its documented [`Exec` API](https://pkg.go.dev/github.com/chaz8081/hbs/v4#Template.Exec) returns a complete string; the [versioned evaluator](https://github.com/chaz8081/hbs/blob/v4.0.0/eval.go) builds a buffer internally, so the existing bounded writer cannot be applied directly. Its [documented compatibility limits](https://github.com/chaz8081/hbs#mustache) require a broader migration review. The original probe lacked a module checksum and failed before execution; an isolated module tidy and offline rerun succeeded. No application dependency was changed.

[Mailgun's Raymond fork](https://github.com/mailgun/raymond) is archived, while [flowchartsman's Handlebars fork](https://pkg.go.dev/github.com/flowchartsman/handlebars/v3) documents its own compatibility limits. These facts do not establish that either is unsuitable for every application. A replacement or broader template language should be selected only after demonstrating existing saved-template compatibility, bounded CPU and output during execution, text versus HTML escaping, no unintended file/network helpers, concurrency safety, maintenance and license. Until then, retain the existing bounded renderer and document the implemented subset; do not claim complete provider syntax support.

## Webhook JSON Schema checks

The existing webhook JSON-value check already rejects duplicate keys, preserves exact decimal comparisons and bounds input. A schema validator must preserve those guarantees, avoid implicit network or file access, and stop expensive compilation and validation when canceled.

An isolated Go 1.25.14 trial of `github.com/lestrrat-go/json-schema` at `v0.0.0-20260905012355-54c59c884709` accepted both `9007199254740993` and the distinct value `9007199254740992` for a schema containing `{"const":9007199254740993}`. Its in-memory resolver rejected a sampled external reference. A repeated-reference probe did not finish within ten seconds and was stopped; because its compilation used a background context, that probe does not establish whether a compilation deadline is honored. The candidate was not added to DevLab. [Another candidate](https://github.com/faustbrian/go-json-schema) documents bounded evaluation and exact numbers, but its v2 documentation requires Go 1.27 while this project currently uses Go 1.25. These observations do not rule out later versions or other uses.

**Next check — platform implementation:** evaluate a maintained validator or isolation strategy against exact numeric equality, local references, offline operation, cancellation of both compile and validation, and resource limits before implementing the webhook schema action. Do not report a schema mismatch or timeout as a successful check. M4.3 remains open.

## Deferred areas

Additional AI workflows and model evaluation, background PWA push verification, and the wider developer-tool integrations remain deferred under the [task tracker](platform-foundation-tasks.md). Researching packages does not reopen those tasks or establish acceptance of an integration.
