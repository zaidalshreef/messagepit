# OTP lookup for scheduled and canceled SMS

Starting candidate: `c753e55c` plus the focused test. In a disposable SQLite local-account workspace, a synthetic developer token stored a correlated SMS scheduled for 30 minutes later. A viewer's direct and correlated OTP API requests each returned HTTP 200 and the same normalized Arabic-Indic code while the record was scheduled. After authorized cancellation, both requests again returned that code; the record remained unreleased. All responses were marked `no-store`.

This documents current inspection behavior: the OTP endpoints read the retained SMS body without filtering on its schedule state. A successful lookup does not mean the message was released or delivered. The test did not exercise notifications, Web Push, a physical device or carrier delivery, and made no product behavior change.

**PASS:** `go test -race ./server/apiv1 -run '^TestScheduledAndCanceledSMSOTPReads$' -count=1 -v` completed in 5.286 seconds. The test used the existing source-mounted development container with offline Go modules and a temporary database.
