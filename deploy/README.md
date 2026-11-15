# MIM DevLab QA deployment

The QA host runs the static application binary in rootful Podman under a systemd Quadlet unit. Deployment reuses the host's cached runtime image; CI builds the application binary and UI but does not build a container image.

The UI uses HTTPS at `https://devmsg.mim.gov.sa` on host port 443. SMTP listens on 1025 with STARTTLS. Capture APIs use HTTPS on ports 8100, 8200, 8201 and 8300, using the same host certificate. The existing `/etc/mim-devlab/mim-devlab.env` remains the host-side configuration source; deployment copies it to a root-only container environment file and preserves its credentials.

On the first container deployment, the installer takes a consistent SQLite backup from the native service into `/opt/mim-devlab/data/messagepit.db` and checks its integrity. Later deployments preserve this container database. The original native database and systemd unit remain on the host for recovery; they are a point-in-time copy, so changes made after cutover live in the Podman database.

The TLS certificate is copied from the host's existing certificate store. The installer checks hostname coverage, key matching and that it remains valid for at least seven days. The source certificate expires on 17 December 2026, and its previous renewal service is stopped; arrange certificate rotation before then and redeploy to copy the renewed files.

The GitLab `deploy-qa` job is manual, waits for the binary and verification jobs, and serializes deployments. It uses the existing `ansible` runner on the jump host and switches to its existing `ansible` account for the preconfigured, pinned SSH route. No SSH key or GitLab variable is created by this repository. The installer verifies HTTPS locally on the target VM before reporting success.
