# DevLab About, documentation and update behavior

14 November 2026. Starting candidate: `257178d`. The inherited About panel linked to a different upstream product and treated its release as a DevLab update. The inherited `version --update` command also used that upstream project's updater. There is no configured MIM DevLab release channel, so the CLI now displays the installed build and explicitly rejects automatic updates. The information API reports the existing `LatestVersion` field as `disabled` without contacting an upstream release feed. The legacy disable-check flag remains accepted. Install or update DevLab through its normal installation process until a real release channel is defined.

The About panel opens the locally served API documentation and retains the original open-source attribution. The SMTP failure settings explain their behavior inline. Misleading upstream contact and license URLs were removed from the API description; the repository's original license remains unchanged. This targeted correction does not complete the requested platform redesign.

- **FAIL, then PASS:** the focused CLI check first found the upstream self-updater. It now verifies local version output, the compatibility flag and rejection of automatic updates without replacing a binary.
- **PASS:** the information API returned the local version and `LatestVersion: disabled` with release checking enabled in configuration. An instrumented HTTP transport observed no release lookup, including for the former `stats.Load(true)` call path.
- **PASS:** scoped OpenAPI source/published-document checks, focused frontend ESLint and an isolated frontend production build. The API link uses the existing webroot-aware resolver.

No browser interaction, deployed installation, real release feed or full regression was tested. The shared preview was not restarted and does not yet serve these frontend changes.
