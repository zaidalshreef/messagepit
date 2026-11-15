# MIM DevLab Linux service

The QA host runs the application as a systemd service with a persistent SQLite database. It does not require a container image. Build the UI and Linux binary from the same commit, then copy the binary and this directory to the host and run:

```sh
sudo bash deploy/install-linux-service.sh ./messagepit <commit-sha> http://devmsg.mim.gov.sa
```

The installer stores binaries by source revision and SHA-256 under `/opt/mim-devlab/releases`, keeps the current release at `/opt/mim-devlab/current`, and preserves the database across releases. It creates `/etc/mim-devlab/mim-devlab.env` only if absent; that root-only file contains the generated initial `admin` password. An administrator can retrieve it directly on the host with `sudo sed -n 's/^MP_LOCAL_ADMIN_PASSWORD=//p' /etc/mim-devlab/mim-devlab.env`. Do not commit or paste the password into logs. Change it after first sign-in.

The initial configuration uses HTTP at port 80, SMTP at 1025, and capture APIs at 8100, 8200, 8201 and 8300. Mailcow must be stopped before using port 80. HTTP and SMTP credentials are unencrypted in this configuration; use the documented TLS settings and a trusted certificate when required. The installer currently supports the HTTP-only QA configuration; adapt its checks before using HTTPS or changing capture ports. Firewall and network routes must allow the selected ports. The installer checks readiness and listener ownership and restores the prior binary, service unit and configuration if startup fails; database migrations are not rolled back automatically.

The GitLab `deploy-qa` job is manual, waits for the build and tests, and serializes deployments. It uses the existing `ansible` runner on the jump host and switches to the existing `ansible` account for its preconfigured SSH route and pinned host keys. The runner must have `tar`, `ssh` and noninteractive `sudo` to that account and on the target. No SSH key or GitLab variable is created by this repository. Deployment from the job requires its own execution evidence.
