# Workspace navigation and inbox UX

Date: 12 November 2026.

## Research and decisions

- [Mailtrap's sandbox workflow](https://docs.mailtrap.io/getting-started/email-sandbox) moves from a project to a sandbox and then to captured messages; its [project-sharing documentation](https://docs.mailtrap.io/email-sandbox/collaboration/sharing-projects) places access management alongside the project. MIM DevLab now separates project discovery, the scoped inbox, and workspace settings. This is a navigation reference, not a claim of feature parity.
- [GOV.UK service-navigation guidance](https://design-system.service.gov.uk/patterns/navigate-a-service/) favors navigation based on the service's main tasks. Shared workspaces expose Projects, Inbox, and Settings, with group, project, environment, and account administration under Settings. Standalone mode retains its channel navigation.
- [Nielsen Norman Group's navigation-label guidance](https://www.nngroup.com/articles/3-ia-mistakes/) supports explicit labels. The inbox names its group, project, and environment; mobile keeps a compact context summary visible and lets users expand the selectors.
- [WCAG 2.2](https://www.w3.org/TR/2023/REC-WCAG22-20231005/) informed visible focus, labeled controls, and consistent navigation. These changes are not a complete accessibility audit.

## Local verification

- **PASS:** A source-mounted open-workspace preview created a synthetic group, project and environment through Settings. Project search found the project, and its card opened the scoped inbox with the chosen environment.
- **FAIL then PASS:** Switching the inbox group initially left the old project in the URL. The URL now tracks group, project and environment; switching and reloading retained the selected context. An unavailable linked project showed an error instead of opening a different project.
- **FAIL then PASS:** An invalid environment link initially started a request for the default environment before showing its error. The corrected flow left the environment unselected and made no scoped inbox request; selecting a valid environment recovered and survived reload.
- **PASS:** A synthetic SMTP message appeared in the legacy default environment, opened in the scoped inbox, and could be inspected. The instance-wide email view remained reachable from Settings, and clearing its search returned to that mailbox.
- **PASS:** With local accounts, a synthetic viewer saw the granted project but not another project in the same group. The restricted project API returned 404, creating a group returned 403, and the viewer could access personal account settings without user-administration controls.
- **FAIL then PASS:** Chromium reported the username input's HTML pattern as invalid. The adjusted pattern rejected an invalid synthetic username and accepted a valid hyphenated one.
- **PASS:** At a 320-pixel viewport the page had no horizontal document overflow; context controls opened with their expanded state exposed. Arabic/RTL and dark appearance were inspected on the project overview and inbox. Some account, sign-in, legacy, and error content remains English.
- **PASS:** `npm run build`, `npm run lint`, and `go test ./...` ran locally; Go tests used an isolated container without the preview database environment. No application image was rebuilt.

The checks above cover selected local workflows, not every browser, assistive technology, protocol, or Mailtrap feature. The separate [Mailpit compatibility baseline](mailpit-compatibility-baseline.md) records unresolved capture/parser differences.
