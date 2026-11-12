# Project connection guidance: local verification

Snapshot: 12 November 2026. These are synthetic browser and local API checks, not deployed-application or release acceptance.

- **Role-aware guidance — PASS:** a local system administrator, project administrator, developer and viewer opened the same synthetic project. The displayed role matched each account. Administrators could open service-credential settings from the guide; a viewer saw the request-an-administrator instruction, and the developer retained the existing record-delete action. Viewer and developer API attempts to issue credentials were denied. The guide itself displays no credential secret.
- **Environment selection — PASS:** switching between two project environments updated the displayed ID and API base. The administrator shortcut opened settings for the selected environment, whose credential list was independent of the first environment.
- **Subpath and responsive layout — PASS for sampled browsers:** a second local development app under `/sandbox/` displayed its scoped API base with the subpath exactly once. The guide was inspected at desktop and 390-pixel widths; the page did not overflow horizontally. Code text uses the existing brand color in the light theme. These checks do not establish complete accessibility, dark-theme or Arabic support.
- **Automated checks — PASS:** frontend lint, frontend packaging and the full `go test -count=1 ./...` suite passed. The first browser pass exposed a default pink code color; the existing brand token corrected it before the final visual check.

The guide cannot infer capture listener addresses or TLS settings from the browser URL and directs users to their administrator for those values. It describes supported authentication rather than claiming complete provider parity. Actual Senaei or other deployed-application configuration, detailed provider contract checks and broader role/browser coverage remain open.
