# CI assertions in open and authenticated workspaces

On 12 November 2026, a real SQLite and HTTP regression test initially failed because the assertion helper required `MESSAGEPIT_TOKEN` even when the workspace did not use authentication. The same test passed after the helper made the token optional. A protected workspace still rejects an unauthenticated assertion; a supplied token is validated and remains outside curl's process arguments. Remote HTTP with a token requires `MESSAGEPIT_ALLOW_INSECURE_HTTP=1`; remote HTTP without a token works directly. An opt-in to HTTP does not disable HTTPS certificate verification.

An isolated local Docker network ran separate source-mounted open and local-account applications and a CI client container. The client captured synthetic SMTP and SendGrid email, Twilio and OurSMS messages, and a webhook. The helper asserted all three channels and produced passing JUnit results in both modes. Missing credentials and remote plaintext credentials without opt-in produced errors; a forbidden-channel assertion produced a failure; an empty-channel observation passed and cleaned up. Credentials and captures were not printed by the helper.

For cancellation, an additional no-auth job container started a real absence observation. Stopping the entire container with SIGTERM yielded exit code 143, a JUnit error result, and zero remaining observations for its synthetic correlation ID. The temporary applications, jobs, network and data were removed; no image was rebuilt. A focused Go integration test also checks this cleanup and covers trusted and untrusted HTTPS.

The full Go suite, `go vet ./...`, focused race-detector checks and Bash syntax checks passed. ShellCheck was unavailable in the local host and existing tools container for this run.

These checks do not establish a real GitLab Runner pipeline, artifact collection, cancellation on every executor, or cleanup after SIGKILL. Existing observations expire if a process is killed before cleanup. The prerequisites and wider CI acceptance in [the task list](platform-foundation-tasks.md) remain open.
