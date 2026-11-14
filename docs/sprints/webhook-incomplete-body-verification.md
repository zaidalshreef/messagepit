# Incomplete webhook request bodies

Webhook capture now rejects a body read error before storing a request or selecting a mock response in standalone, open and local-account modes. The response is HTTP 400 with a generic error; it does not contain the partial body or the underlying read error. The request body is closed. Capture authorization still runs first in local-account mode. A later complete request can be captured normally.

- **FAIL, then PASS:** A synthetic reader returning an error with no bytes or partial bytes previously produced HTTP 200 in standalone mode and stored the incomplete request. The same focused test now rejects it without a capture, and verifies all three modes, credential denial before reading, recovery and isolation from a second environment.
- **PASS:** An actual loopback HTTP request that declared a longer `Content-Length` than the bytes sent returned 400 without a capture. This uses a disposable in-process listener, not an external receiver.
- **PASS:** A focused size-boundary test confirms the existing policy: an oversized standalone body is truncated to 10 MiB and captured, while open and local-account modes reject it with HTTP 413 and store nothing. This fix does not change that truncation behavior.

The first test setup also failed to create a second project because its synthetic name was duplicated; the fixture was corrected and the same original defect was reproduced before the implementation change. Other request-body transports and clients have not been exhaustively tested.
