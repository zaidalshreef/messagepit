# AMP content in multipart email capture

Date: 14 November 2026. Starting candidate: `75b8082`. Tests use synthetic local captures.

The [multipart send reference](https://documentation.mailgun.com/docs/mailgun/api-reference/send/mailgun/messages) accepts an `amp-html` field. DevLab stores it as a `text/x-amp-html` MIME alternative, after plain text and before HTML, following the [AMP email structure](https://amp.dev/documentation/guides-and-tutorials/learn/email-spec/amp-email-structure). If no plain-text or HTML fallback is supplied, an empty plain-text fallback is added. Recipient variables are expanded under the existing shared work limit; a supplied AMP field remains literal with respect to saved-template model variables, like supplied text and HTML fields. Scheduled captures retain the prepared MIME.

The inbox renders the ordinary fallback and can show the decoded AMP alternative as escaped source; see [AMP source inspection](amp-source-inspection.md) for its limits. The original encoded part remains available in the raw message. This workflow does not render or validate AMP, fetch resources, verify sender eligibility or predict any email client's behavior. AMP counts toward existing request, expanded-batch, template-output and MIME-part limits; the maximum number of attachment and inline files is 996 when an AMP part is present.

- **FAIL, then PASS:** ordinary and AMP-only scheduled requests returned HTTP 400 in standalone, open and local-account modes. The unchanged tests now capture the typed MIME part, verify order and fallback behavior, and release the queued AMP-only message.
- **PASS:** valid and malformed input, validation-only, case-preserving recipient personalization, viewer denial, environment isolation, 996/997-file boundary, expanded-output limit, saved-template fallback and template-output limit. The full local multipart, shared MIME-builder and other JSON email adapter packages passed.
- **PASS:** the official Node SDK 8.2.2 sent `amp-html` to a disposable network-isolated standalone listener; raw source retained its type, order and content. No external request or delivery occurred.
- **Limits:** AMP validity, AMP rendering, client compatibility, full application regression and deployed behavior remain unverified.
