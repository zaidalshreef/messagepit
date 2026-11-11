# Approved AI provider selection

Status: implemented and verified locally on this branch. This slice implements the user's decision that administrators approve providers and models and users choose one for each request. The first configuration interface is an operator-managed file; an in-product administrator interface remains future work.

## Contract

- An administrator configures a bounded list of named OpenAI-compatible API or local providers and explicit model IDs. Provider API keys come from named server environment variables and are never returned to browsers, logs or audit records.
- A remote API provider uses verified HTTPS. A local provider may use loopback HTTP; other destinations require HTTPS. Redirects are refused. Captured content is sent only after an authorized user explicitly selects an approved provider and model and requests a summary.
- `GET /api/v1/environments/{env}/ai` requires environment read permission and returns only provider/model IDs, labels, type and destination origin. It includes `enabled` for existing clients.
- `POST .../{kind}/{record}/summary` accepts `{"provider":"id","model":"id"}`. Unknown or partial choices fail before a provider is contacted. An empty body remains compatible when exactly one model is configured; multiple models require a choice.
- The UI shows the selected destination and the record fields sent. Email subject and body, SMS body, or webhook method, path and body are sent; attachments, webhook headers and query strings are excluded. Model output is displayed as text and remains untrusted.
- Existing `MP_AI_BASE_URL`, `MP_AI_MODEL` and `MP_AI_API_KEY` settings remain a single approved model. A provider file and legacy settings cannot be combined. Invalid or unreadable configuration fails startup rather than silently disabling protection.
- A model may explicitly disable vLLM thinking when needed. A response stopped by a token limit or another non-success finish reason is an error, not a completed summary.

## Tasks and verification

1. **Catalog and client:** validate bounded administrator configuration, resolve secrets server-side and preserve the legacy single-model path. Test duplicate IDs, unsafe URLs, missing keys, model selection and incomplete responses.
2. **API and UI:** list safe choices after authorization, validate selection before sending data, and show the destination and content disclosure. Test two providers, unauthorized users, guessed IDs, malformed input and secret exclusion.
3. **Integration:** run the focused and full local checks, exercise the browser selection flow, and invoke the approved MIM endpoint with synthetic content. Record the model ID, outcome and limits without storing credentials or captured data.

On 2026-11-11, the initial model-selection API test failed and passed after implementation. Catalog/config, scoped access, malformed inputs, provider errors, deadline, response truncation and secret-exclusion tests passed. A Chrome smoke selected and changed providers, verified the disclosure and displayed a synthetic local summary with no console warnings or errors. A synthetic request to the approved MIM model ID `model` completed; a separate non-root, read-only Docker test captured email and summarized it with an approved loopback model. These checks do not prove the whole platform or a GitLab deployment is ready.

Future work includes administrator UI, provider health and lifecycle controls, rate and cost limits, additional provider protocols, and per-project provider policy. These require the same authorization and data-handling boundary.
