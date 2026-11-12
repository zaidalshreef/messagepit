# Environment integration navigation

Date: 13 November 2026. Starting candidate: `ed97d67` plus this change. Browser fixtures use disposable databases, accounts and synthetic messages.

Mailtrap's public documentation places [integration instructions inside the selected sandbox](https://docs.mailtrap.io/email-sandbox/setup/sandbox-smtp-integration) and offers [focused email inspection views](https://docs.mailtrap.io/email-sandbox/testing/email-template). MIM DevLab now places its existing environment-specific connection guide beside captured data, while retaining project and credential management in settings. This is an information-architecture improvement, not a claim of Mailtrap feature parity.

- **FAIL, then PASS:** A browser check initially could not find integration instructions in the inbox. It now opens the guide for the selected environment and returns to the same selected capture.
- **PASS:** A local-account fixture switched between two environments, verified that the guide updated, followed the administrator link to the correct environment's credential settings, and reopened those settings from the original project guide. A viewer saw the administrator-contact instruction, had no credential-management link, and received 404 for another project's environment.
- **PASS:** An existing scoped email-address inspection fixture exercised filtering, empty and truncated results, safe output, and a synthetic tracker in the reorganized inbox. Keyboard activation and 1440-pixel light and 320-pixel Arabic/RTL dark browser layouts were checked; the latter had no page-level horizontal overflow.
- **PASS:** Frontend lint and build completed without rebuilding an application image.
- **FAIL, then PASS:** The disposable local-account container initially rejected HTTP because Docker's network peer was not loopback. The fixture was restarted with the documented explicit development HTTP option and matching public origin; product authentication defaults were not changed.

The guide's detailed instructions remain English and are marked as such in Arabic mode. Capture listener addresses and TLS settings are not automatically discovered. The browser checks do not establish full accessibility, other browsers, real mobile-device behavior, or client-specific email rendering.

To repeat, start separate fresh workspaces on `8044` (open, SMTP `1044`) and `8045` (local accounts with a synthetic administrator password). Seed only the disposable open workspace with `scripts/fixtures/scoped-email-links-seed.py --smtp-port 1044`, then run `scripts/fixtures/environment-integration.browser.js` and `scripts/fixtures/environment-integration-auth.browser.js` using `playwright-cli run-code`. The authenticated fixture creates users, groups, projects and environments; never run it against an existing workspace.
