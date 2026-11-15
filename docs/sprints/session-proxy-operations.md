# Local-account HTTPS and sign-in limits

Local accounts, an open workspace, HTTP and HTTPS remain separate deployment
choices. This guide describes the existing local-account session behavior; it
does not configure or validate a particular deployment.

## HTTPS and certificates

For direct HTTPS, set the exact public origin and the UI certificate pair. For
example, when clients use port 8025:

```sh
export MP_LOCAL_AUTH=1
export MP_LOCAL_PUBLIC_URL=https://devlab.example.test:8025
export MP_UI_BIND_ADDR=0.0.0.0:8025
export MP_UI_TLS_CERT=/etc/devlab/tls/fullchain.pem
export MP_UI_TLS_KEY=/etc/devlab/tls/private-key.pem
```

Supply the administrator bootstrap password separately as described in the
[local sign-in guide](../../README.md#local-sign-in-for-shared-projects). Use a
certificate for the public hostname and a chain trusted by clients. The chain
file should include the leaf and needed intermediates; restrict access to the
private key. `sans:` certificates are temporary self-signed test certificates.
The direct listener loads its pair at startup; restart it after rotation and
expect in-memory sessions to be invalidated. UI TLS settings are independent of
capture API and SMTP TLS settings.

When TLS terminates at a proxy, configure the certificate and renewal there,
leave the UI TLS pair unset, bind the application to loopback, and have the
proxy reach it over that same loopback network namespace. Protect the
application listener from other clients and ensure the proxy serves only the
intended HTTPS entry point. Set `MP_LOCAL_PUBLIC_URL` to the public HTTPS
origin, including a non-default port. Forwarded headers alone are not trusted
as proof of TLS or of a client address.

Check the actual deployed hostname and chain from a client with the relevant
root CA installed. For a private CA, a focused check can use:

```sh
curl --fail --cacert /path/to/trusted-root.pem https://devlab.example.test:8025/readyz
```

This is a configuration example, not evidence about a deployed certificate,
its renewal, or the safety of a particular proxy topology. TLS clients should
verify the hostname and certificate chain; see the [Go TLS documentation](https://pkg.go.dev/crypto/tls#Config).
For explicitly enabled remote HTTP, credentials and cookies travel without
transport encryption; the [transport choices](../../README.md#transport-choices)
describe that option.

## Shared-proxy sign-in limit

The application deliberately uses the direct connection peer rather than
`Forwarded` or `X-Forwarded-For` for its per-peer login limiter. Each process
allows a burst of ten attempts per direct IP, then refills one attempt every
three seconds. Successful and unsuccessful attempts both count. At most four
password checks run concurrently per process; excess attempts receive HTTP
429 and can retry. These limits and sessions are in memory and reset on restart.

Consequently, clients behind the same proxy or NAT share the peer's bucket;
one client can temporarily delay another. An edge proxy can apply an additional
per-client limit for fairness, but it cannot remove the application's shared
bucket. If the proxy itself uses forwarded addresses, its operator must limit
trust to the actual upstream proxy addresses; see [NGINX real-IP configuration](https://nginx.org/en/docs/http/ngx_http_realip_module.html).
Choosing a higher-capacity or client-aware application limiter would require a
separate design and verification of the trusted-proxy boundary. Multiple app
processes do not share login limits or browser sessions.
