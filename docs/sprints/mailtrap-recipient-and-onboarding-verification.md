# Mailtrap comparison: inbox and connection guide

Date: 13 November 2026. Starting candidate: `bc08a72` plus this change. All browser fixtures use disposable local databases and synthetic accounts and captures.

Mailtrap's [sandbox guide](https://docs.mailtrap.io/getting-started/email-sandbox) places integration instructions in a project sandbox and then takes the user to captured email. Its [header guide](https://docs.mailtrap.io/email-sandbox/testing/email-headers-and-bcc) also makes sender and recipient information part of inspecting a message. DevLab already offers project and environment selection, an integration view, and email inspection views; this pass makes two related tasks easier while retaining its own MIM-referenced identity.

- **FAIL, then PASS:** Three synthetic emails with the same subject and sender but different recipients were indistinguishable in the inbox. Email rows now show available To addresses, and the correct message can be selected without opening all three. Multiple recipients and a message with no To header are covered in a separate SMTP fixture.
- **FAIL, then PASS:** An empty environment showed no direct action for connecting an application. Its empty channel now opens the current environment's connection guide, moves keyboard focus to its heading, and keeps the selected project. Empty search results and cross-channel search do not show this shortcut.
- **PASS:** Selected Chromium checks covered local-account and open workspaces, keyboard navigation, project context, selected-message details, the 390-pixel first inbox viewport, and 320-pixel Arabic/RTL dark layouts. The new shortcut and recipient labels are translated. The existing inbox fixture passed with multiple and missing recipients.
- **PASS:** Frontend build and lint passed. The design detector reported no findings in the changed Vue components; 60 advisories and two warnings remain in the existing shared stylesheet. No application image was rebuilt.
- **PASS:** The existing preview was backed up using SQLite's online backup. After restart, the database integrity check passed, all rows in its 22 tables matched the backup, and the served JavaScript and CSS matched the tested build.

The first rerun after restarting the authenticated fixture timed out because restart invalidated the synthetic browser session; signing in again allowed the same check to pass. A subsequent fixture initially selected both the visible project name and its hidden option; narrowing the assertion to the visible context corrected the fixture and the rerun passed.

The browser tests cover selected Chromium views, not physical phones, other browsers, complete accessibility or full Arabic localization. Width presets use a browser renderer; they do not reproduce Gmail, Outlook or other client rendering engines. Complete Mailtrap feature or API parity is not claimed.
