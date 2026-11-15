# MIM DevLab: AI across the developer and QA platform

Updated 2026-11-11. This is a capability plan, not a claim that the listed features are implemented. The goal is broad coverage of useful AI workflows throughout the platform and testing of applications that themselves use AI. No finite list can guarantee every future use case; keep the catalog extensible and add an item when a real workflow and owner are identified.

**Release scope decision, 15 November 2026:** all AI work is deferred to a later phase, including remaining security/privacy review, new workflows, expanded model support and evaluation. Existing optional AI implementation and evidence are preserved; do not add, extend, or verify AI capabilities in the current scope. The live MIM endpoint is not a current-scope requirement. The [implementation backlog](platform-foundation-tasks.md) records deferred AI tasks.

## Existing implementation (preserved; outside current scope)

- Administrators configure an approved catalog of OpenAI-compatible providers and model IDs in workspace settings or an operator-managed file; authorized users select an approved provider and model for an explicit summary request. Remote HTTP requires an explicit allowance. The current implementation does not support every vendor's native API.
- The existing project inbox can request a summary of a selected email, SMS or webhook. It discloses the destination and data classes, excludes attachments, webhook headers and query strings from the summary input, and does not automatically execute model output.
- A local synthetic provider and a synthetic request to the supplied MIM vLLM endpoint have returned complete summaries. That is bounded evidence for those requests, not proof of general model quality, availability, privacy terms, feature parity or other use cases.
- Local username/password accounts remain the only human sign-in. AI is optional; capture and testing must still work with AI disabled or unavailable.

## Use-case catalog

All rows below are **planned candidates** unless identified as current above. Results are suggestions or test evidence, not automatic authority to change application code or infrastructure.

| Area | User task and possible AI assistance | Input and useful output | Priority |
| --- | --- | --- | --- |
| Captured email, SMS and webhooks | Summarize a selected capture, explain malformed MIME, delivery state, missing fields or likely test failure. | Only explicitly selected and disclosed fields; concise explanation with references to the selected record. Summary exists; deeper analysis is planned. | P0 |
| Test planning | Turn a selected requirement or API contract into happy-path, negative, boundary, accessibility and security test ideas. | User-supplied text or authorized documents; reviewable test cases, assumptions and traceability. | P1 |
| Test data | Propose synthetic users, multilingual strings, edge cases and schema-valid or intentionally invalid payloads. | Approved schema and synthetic constraints; reproducible fixtures with seed and validation results. Never silently use real personal data. | P1 |
| API development | Explain OpenAPI contracts, propose requests and assertions, compare example responses and draft safe mock rules. | Selected contract and responses; editable request/response examples validated by normal tools. | P1 |
| Failure investigation | Explain a selected failing test, CI report, stack trace, sanitized log or message timeline; group related errors and suggest next checks. | Scoped, selected artifacts; evidence links, uncertainty and suggested diagnostics. | P1 |
| Test authoring and maintenance | Draft unit, integration, browser, contract and regression tests; propose assertions and explain flaky failures. | Selected source or test artifacts; reviewable patch or snippet, plus deterministic test results when separately run. | P2 |
| Message scenarios | Suggest email/SMS/webhook cases, invalid recipients, retries, malformed payloads, localization and correlation assertions. | Supported simulator contract; editable scenarios that cannot claim unsupported provider behavior. | P2 |
| Documentation and onboarding | Explain a project, generate integration examples, summarize changes and draft runbooks. | Authorized selected docs and code; citations to available source and an editable draft. | P2 |
| Developer troubleshooting | Explain selected code, logs, errors, migrations, configuration names and dependency relationships; suggest small fixes. | Explicitly selected source/artifacts with secret handling; evidence-based suggestions or a proposed patch. | P2 |
| CI/CD and release | Summarize selected job failures, compare test reports and propose pipeline changes or release notes. | Authorized job artifacts, sanitized traces and configuration; suggestions and separate actual job results. | P2 |
| Observability | Summarize selected logs, traces and metrics, identify correlations and propose hypotheses. | Scoped time range and authorized signals; timestamped evidence, uncertainty, no automatic production queries. | P2 |
| Security and privacy review | Explain scanner findings, suggest test cases and identify risky data flows or prompt-injection attempts. | Explicitly authorized source/reports or synthetic payloads; reviewable findings and links, never a security-pass claim. | P2 |
| Accessibility, UX and localization | Suggest keyboard, contrast, language, RTL and screen-state tests; draft translations for human review. | Selected UI copy, screenshots or test results where an approved model accepts that modality. | P2 |
| AI application testing | Compare prompts and models, test JSON/schema adherence, tool calls, retrieval, citations, refusal, safety, latency and cost. | Versioned synthetic datasets and rubrics; per-case results, metrics, diffs and reproducible model/provider settings. | P2 |
| Retrieval and knowledge | Answer questions over explicitly connected project docs with source citations and access-controlled retrieval. | Selected, indexed sources with per-user authorization; grounded answer and citations, or an explicit no-evidence response. | P3 |
| Multimodal workflows | Evaluate document, image, screenshot, audio or video input/output where a selected model actually supports it. | Explicitly selected synthetic/authorized artifacts; typed output, modality limits and separate quality checks. | P3 |
| Controlled assistants | Combine approved read-only tools to investigate a selected project and propose a sequence of steps. | Scoped permissions, tool-use transcript and bounded run; proposed changes require review and explicit authorization. | P3 |
| Advanced model operations | Consider fine-tuning, local model lifecycle, quantization, embedding indexes or external evaluation products only for a demonstrated need. | Separate data, compute, licensing, privacy and operational review; no implied support today. | Later |

P0 addresses the existing messaging product; P1 depends on the secure project foundation and actual workflow demand; P2/P3 follow only after their prerequisite tools and policies exist. Priorities are ordering, not a promise to ship every row.

## Provider, model and capability model

1. An administrator approves each destination, credential reference, provider type and model ID. A user chooses among choices authorized for their project and task; users cannot supply an arbitrary endpoint or select an unapproved model. Do not expose credentials or credential-variable names to ordinary users.
2. Maintain an explicit, versioned capability matrix per provider/model: chat, context limits, structured output, tool calls, embeddings, vision, audio, streaming and usage reporting only when actually supported and tested. A common API shape does not imply feature parity. Start with the existing OpenAI-compatible chat path; add native adapters only for a real consumer and contract tests. [vLLM](https://docs.vllm.ai/en/latest/serving/openai_compatible_server/) and [Ollama](https://docs.ollama.com/capabilities/tool-calling) document different supported interfaces and capabilities.
3. Show the destination, model, selected inputs, potential external transfer and a bounded request preview before each request. Do not send captured content or attachments automatically. Offer local-only choices when approved and available; local container reachability must be verified rather than assumed.
4. Configure timeouts, request and response limits, token budgets, concurrency, quotas, cancellation and clear failure states. Do not silently fall back to another model or provider. Measure latency, errors and usage without recording prompts, responses, credentials or personal data by default.
5. The provider screen is available to system administrators; per-project model policies, model discovery, automatic routing and provider health remain later slices. Model discovery must never auto-approve a model. Cost estimates are informative until usage and pricing are independently verified.

## Security, consent and tool boundaries

- Treat messages, repository files, logs, retrieved pages, images and model responses as untrusted data. Prompt injection can arrive through an external artifact; prompts alone are not an authorization boundary. See [OWASP's prompt-injection guidance](https://genai.owasp.org/llmrisk/llm01-prompt-injection/).
- Enforce project/environment permissions before collecting data, before each tool call and again when returning results. Retrieval must enforce the source's access rules, including revocation. Do not use one project's material to answer another project's request.
- Default to explicit, user-initiated, read-only assistance. For a future action tool, define a minimal typed contract, target allowlist, role and scope; show the exact proposed action and require the appropriate user authorization before execution. Never allow model instructions to expand privileges, select arbitrary hosts or bypass existing approvals.
- Use synthetic fixtures for development and evaluation. Apply retention limits, deletion, secret handling, content redaction and data residency policies approved for the selected provider. Redaction is a defense in depth measure, not proof that all sensitive data was removed.
- Distinguish a model suggestion, a validated structured result, a test actually run, and a human-approved change. Never turn a model's confidence, a missing artifact or a simulated action into a pass.

## Evaluation and observability

For each shipped use case, record its owner, intended users, approved inputs, prompt/version, model configuration, dataset provenance, expected behavior and failure thresholds. Run representative English/Arabic and multilingual, empty, long, malformed, hostile and permission-denied examples where applicable. Include deterministic checks for schema, authorization and no unintended network calls; use human review for factuality, usefulness and translations. Keep reports scoped and free of secrets or message bodies by default.

Track correctness, groundedness, task completion, refusals, schema validity, isolation, latency and resource usage separately; do not use a single score as proof of safety. Re-run a baseline before changing models, prompts, adapters or policies and retain both failure and rerun evidence. Align risk review with the [NIST AI Risk Management Framework](https://www.nist.gov/itl/ai-risk-management-framework) and review current [OpenTelemetry GenAI conventions](https://opentelemetry.io/docs/specs/semconv/gen-ai/) before instrumenting; conventions and provider APIs can change.

## Delivery sequence

The sequence below is future work. Do not start it until the user reopens AI scope.

1. **Harden the existing summary flow:** verify exact field disclosure, cross-project denial, provider failure, prompt injection as data, secret exclusion and disabled-AI behavior with deterministic fixtures.
2. **Add one repeatable AI evaluation workflow:** version a small synthetic summary dataset, compare an approved mock and the permitted MIM model separately, record case-level results and keep unverified model quality explicit.
3. **Add one practical P1 workflow:** choose test-case generation or failure explanation based on an actual user task. Build the smallest scoped API/UI flow and validate generated output with existing tools; no automatic code edits.
4. **Expand provider capabilities and AI-assisted platform tools one at a time:** add contract fixtures and security/evaluation coverage before exposing a capability or vendor adapter.
5. **Evaluate retrieval, multimodal models and controlled assistants later:** introduce only after source permissions, data governance, isolation, action authorization and operational ownership are proven.

Each increment records the exact candidate and test outcome. A model endpoint returning a plausible answer is not a release or security acceptance gate by itself.
