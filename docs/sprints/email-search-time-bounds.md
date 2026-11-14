# Inclusive time bounds in local email search

Captured-email search stores capture times in whole milliseconds. The inclusive `fromdate` bound now advances to the next stored millisecond when the requested time falls between two millisecond ticks. An exact millisecond remains inclusive. The inclusive `todate` bound is unchanged. For example, a capture at `.100` seconds is excluded by a lower bound of `.100000001` and included by an upper bound of `.100999999`. Date/time inputs with more than nine fractional digits are rejected rather than silently truncated by the parser.

The [messages API reference](https://postmarkapp.com/developer/api/messages-api) specifies inclusive date/time filters. Local search continues to use the stored capture time, existing Eastern-time interpretation for offset-free values, scoped ownership checks and pagination. The response's `ReceivedAt` currently comes from the MIME `Date` header and may differ from the capture time used by the filter; that separate timestamp-contract issue remains open.

- **FAIL, then PASS:** submillisecond lower bounds previously included a capture before the requested time; an over-precision input was also silently truncated. Focused SQLite handler checks now cover exact and fractional bounds, excess precision, narrow empty ranges, upper-bound behavior, explicit and Eastern offsets, pre-epoch rounding, pagination, credential and environment isolation, and recovery after invalid input.
- Browser, rqlite, deployed clients and full-repository regression remain unverified. No real email was delivered.
