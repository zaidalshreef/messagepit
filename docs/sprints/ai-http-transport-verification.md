# AI provider transport: local verification

On 12 November 2026, the original provider catalog rejected a remote HTTPS destination labeled local and did not accept an explicit remote HTTP option. Those three focused cases failed before the change and passed after it. Remote HTTP remains rejected unless explicitly enabled; invalid URL schemes are rejected. A separate check confirms that enabling HTTP does not bypass certificate verification for HTTPS.

Two bind-mounted open-workspace applications used a separate synthetic OpenAI-compatible HTTP provider on an isolated Docker network. One configured the provider catalog with `allow_insecure_http: true`; the other used the single-model `MP_AI_ALLOW_INSECURE_HTTP=true` setting. Both captured a synthetic webhook and returned a synthetic AI summary without sign-in. No image was rebuilt. The temporary containers, network and configuration were removed.

The supplied MIM vLLM `/v1/models` hostname did not resolve from the host during this check. No model list or inference result from that service is claimed.
