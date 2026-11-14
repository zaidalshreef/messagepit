# Legacy SMS GET ingress assessment

**Decision: blocked for a complete shared adapter.** A synthetic probe of one unchanged client loses message or recipient information before a normal query parser receives it. Returning success for that request would misrepresent the captured message. No GET adapter was added; existing simulated SMS capture is unchanged. This is a compatibility finding, not a carrier delivery or deployed-application test.

## Inspected clients

The following are local Git objects, not claims about the current remote or deployed versions. The repositories were read only.

- The .NET notification client at `/Users/zaid/Documents/MIM21/tohemmona/notificationservice`, commit `1737c0adbc855e0bfc535a3140805947c90f6825`: `MIM.Notifcations.Services/SMS/RestSms.cs` (blob `c318616cfc041a0043fad6d184eabefa6665eda8`), `SMSProvider.cs` (`541e1ee857b8a2b3493f6904e195446a936a98c6`), `ISMSProvider.cs` (`fc64e04864b612164a849ce598832522fa662dab`) and `MIM.Notifcations.Core/Domain/SMSSetting.cs` (`96dbcfd57325272d439bcac73b4a7f9426cc2a0b`). The service project targets `netcoreapp5.0`. It inserts raw values into `SMSServiceUrl` with `string.Format`, then issues a request. The source contains a URL setting, but how the isolated deployed environment supplies that setting remains unverified. The single-recipient overload treats a successful HTTP response as success without inspecting its body; the batch overload expects the trimmed body `100`. These response observations are source inspection, not a batch runtime test.
- The Java worker at `/Users/zaid/Documents/MIM21/adaa-worker`, commit `943c3a41438c5d390e62af4cec1e72cc729ec09b`: `src/main/java/sa/gov/mim/adaaworker/service/SmsService.java` (blob `c3ea03bad7c2386436e0217a6a42f5752ede9ec6`). It builds a GET URL with credentials and message in query parameters, uses a hard-coded HTTPS endpoint and logs the response. Its `pom.xml` specifies Java 11 and Spring Boot 2.7.0. No application-code endpoint override is visible in that service; its actual deployment and effective dependencies were not examined.

The [provider's published GET/POST description](https://oursms.net/files4Download/EngApi.pdf) describes a basic query contract and a numeric success response, but does not establish either deployed URL template or the Java client's exact `return=full` response contract.

## Synthetic .NET observation

**PASS — reproducible observation; FAIL — faithful capture for the tested template.** The fixture copies the four exact committed client files into a temporary project, supplies only synthetic settings and data, and calls a loopback HTTP listener in a container with external networking disabled. It uses the locally available .NET SDK 9.0.319 and minimal dependency stubs; the original service targets .NET 5. The actual .NET 5 runtime, complete application, configuration and deployment remain **UNVERIFIED**.

Using the synthetic query template in the fixture, the single-recipient method returned success for all four inputs after the loopback receiver responded successfully. The listener's standard query parser observed:

| Message case | Message matches | Recipient matches | Recipient missing |
| --- | --- | --- | --- |
| Plain text | Yes | No | No |
| Contains `+` | No | No | No |
| Contains `&` | No | No | No |
| Contains `#` | No | No | Yes |

The generated recipient begins with a plus, which the test parser decodes as a space. Some unescaped query characters could be handled differently by a purpose-built parser, but the fragment case is more fundamental: the message tail and following recipient never reached the listener. URI fragments are handled separately from the retrieved resource ([RFC 3986 section 3.5](https://www.rfc-editor.org/rfc/rfc3986#section-3.5)); a receiver cannot reconstruct data absent from the HTTP request. This result applies to the tested template and .NET 9 probe, not every possible configuration or runtime.

To repeat using only a local image and exact Git objects:

```sh
python3 scripts/verify-legacy-sms-dotnet-probe.py \
  --application-repository /Users/zaid/Documents/MIM21/tohemmona/notificationservice
```

The script checks the commit and blob identities, requires its pinned SDK image to exist locally, uses `--pull=never --network none`, removes the temporary project on exit and prints only boolean observations. No credentials, message contents or raw URLs are printed. A successful probe establishes the reproduced loss, not adapter acceptance.

## Ingress and runtime boundary

The existing DevLab SMS listener registers POST JSON paths and uses header-based service credentials, existing scoped capture and transactional credential checks. A credential in a GET query would be a new sensitive ingress contract; the receiver, reverse proxies and client logs all need an explicit query-redaction policy. Open workspaces are anonymous by design, so a state-changing GET also needs a deliberate approach to accidental navigation, prefetch and replay. Repeated requests can create duplicate captures; no unchanged client idempotency key was established. None of these requirements is satisfied merely by adding a parser.

The Java worker has an additional client-side boundary. The [Spring Boot 2.7.0 BOM](https://raw.githubusercontent.com/spring-projects/spring-boot/v2.7.0/spring-boot-project/spring-boot-dependencies/build.gradle) manages Spring Framework 5.3.20, whose [`HttpAccessor`](https://raw.githubusercontent.com/spring-projects/spring-framework/v5.3.20/spring-web/src/main/java/org/springframework/http/client/support/HttpAccessor.java) logs the full request URL at DEBUG. If that logger is enabled, a DevLab receiver cannot prevent the client from logging query credentials or content. Actual effective dependencies and logging settings are **UNVERIFIED**. A controlled test needs sanitized client and ingress logs while retaining appropriate audit visibility.

The Java service's hard-coded HTTPS URL requires an isolated test-only routing mechanism and a certificate trusted by that client; both remain **UNVERIFIED**. No trust or certificate verification should be disabled. The local machine did not have the exact Java 11 and Spring dependency runtime needed to exercise that source. A test must prevent external egress, use only synthetic credentials/data, verify the exact response handling and character fidelity, and leave the real application repository unchanged.

## Next check

Messaging integration owner: obtain isolated, matching .NET 5 and Java 11 dependency runtimes and repeat the reserved-character and response tests against synthetic loopback receivers, retaining this original result. Determine whether an approved runtime-only mechanism can encode values before the .NET client constructs the URL, and verify routing, test-only TLS trust, query-log sanitization and an explicit scoped credential/replay contract. If the original data cannot reach the receiver faithfully under the no-code-change constraint, record that incompatibility rather than returning simulated success. Implement one generic local adapter only after these prerequisites and its error, isolation and recovery behavior are demonstrated.
