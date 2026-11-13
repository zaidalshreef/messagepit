# Concurrent middleware and preview CORS

Date: 13 November 2026. Starting candidate: `59f5a11` plus the AI output tests that exposed this issue. All requests and origins were synthetic.

- **FAIL:** A focused AI-capacity race run found concurrent reads and writes of the lazily initialized HTML-preview route matcher. A separate 32-request first-use test reproduced the race. Another focused test showed that reusing the cached matcher after changing the configured webroot failed to apply the expected preview CORS check under `/sandbox/`.
- **PASS:** The matcher is now compiled once for the path beneath the configured webroot and is never mutated by requests. The same concurrent race test and webroot test pass, including blocked cross-origin API and preview requests and nonmatching paths. The original AI-capacity race run passes after the correction. The full Go suite and `go vet` passed on the combined candidate.

The tests cover selected API and preview paths, not the complete CORS, proxy, session or browser security matrix. The application's runtime webroot is configured at startup; the test also exercises distinct webroot configurations in one process. Broader M1.2 verification remains open.
