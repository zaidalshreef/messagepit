# Attachment names in local email reads

The local outbound message detail and search responses now list each MIME part once. The parser can report the same inline part in both attachment and inline collections; the shared response summary removes that duplicate by part ID. Distinct parts with the same filename remain separate. If a part has no ID, it remains in the response rather than being merged by name. The stored message, attachment data and raw MIME are unchanged.

The [messages API reference](https://postmarkapp.com/developer/api/messages-api) documents attachment names in outbound detail and search results. These responses describe local simulated captures and do not establish external provider behavior or delivery.

- **FAIL, then PASS:** one referenced inline part appeared twice before the change. Focused unit and SQLite handler checks now cover duplicate part IDs, different parts sharing a filename, empty IDs, both read endpoints, authorization and environment isolation, and recovery after a rejected read.
- The [original reproducer](email-attachment-content-id.md#separate-known-read-issue) and baseline evidence are retained. Browser, rqlite, deployed clients and full-repository regression remain unverified.
