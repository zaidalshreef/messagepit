# MIM DevLab Linux service

The QA host runs the application as a systemd service with a persistent SQLite database. It does not require a container image. Build the UI and Linux binary from the same commit, then copy the binary and this directory to the host and run:

```sh
sudo bash deploy/install-linux-service.sh ./messagepit <commit-sha> http://192.168.122.63:8025
```

The installer stores revisioned binaries under `/opt/mim-devlab/releases`, keeps the current release at `/opt/mim-devlab/current`, and preserves the database across releases. It creates `/etc/mim-devlab/mim-devlab.env` only if absent; that root-only file contains the generated initial `admin` password. An administrator can retrieve it directly on the host with `sudo sed -n 's/^MP_LOCAL_ADMIN_PASSWORD=//p' /etc/mim-devlab/mim-devlab.env`. Do not commit or paste the password into logs. Change it after first sign-in.

The initial configuration uses HTTP at port 8025, SMTP at 1025, and capture APIs at 8100, 8200, 8201 and 8300. These ports are separate from Mailcow. HTTP and SMTP credentials are unencrypted in this configuration; use the documented TLS settings and a trusted certificate when required. The installer currently validates this HTTP-only QA configuration and its standard ports; adapt its checks before using it with HTTPS or different ports. Firewall and network routes must allow the selected ports. The installer checks readiness and listener ownership and restores the prior binary and service unit if startup fails; database migrations are not rolled back automatically.

The GitLab `deploy-qa` job is manual, waits for the build and tests, and serializes deployments. It requires an eligible `ansible` runner with a preconfigured, authenticated SSH route to the jump host and pinned host keys for both hops. The runner must have `tar`, `ssh` and noninteractive `sudo` on the target. No SSH key or GitLab variable is created by this repository. Until such a runner and route are verified, deployment from the job remains unverified.
