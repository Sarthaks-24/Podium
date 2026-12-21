# Operations

How to install, configure, check, back up and upgrade podium on its VM, and how to run it on your own machine. What to do on a contest day, and the dry run with real students, are in `docs/RUNBOOK.md`.

Status (2026-11-15): podium has run in production on a Google Cloud VM with its own domain (V4-26, "Google Cloud" below) since `v2.0.0` Billota (V4-27); `v2.0.0` to `v2.0.2` have run there. The install, upgrade, rollback, restore, alert and load procedures here are written from the code and tested in WSL2. Sections that depend on a drill say "not yet proven on the VM" where the drill has not run.

## Install

Target: Ubuntu 24.04 LTS on **amd64 or arm64**, cgroup v2 (the default), 2 GB RAM or more. A release holds binaries for one of them: `make release` builds amd64 (`podium-<version>.tar.gz`), `make release ARCH=arm64` builds arm64 (`podium-<version>-arm64.tar.gz`), and `install.sh` refuses a release built for another processor than the machine's (the `arch=` line of its `MANIFEST`). On arm64 isolate is built from source, since upstream publishes no arm64 package. Production runs on the amd64 Google Cloud VM in "Google Cloud"; the arm64 build stays for anyone hosting on an ARM machine.

```sh
tar xzf podium-<version>.tar.gz && cd podium-<version>
sudo ./install.sh
```

`install.sh` is idempotent and runs these steps in order. Name steps to run only those, for example `sudo ./install.sh packages isolate`. A fresh install with nothing filled in yet always reaches the end: steps that need a value you have not set skip themselves with a message naming it, and the checklist at the end lists what to fill in.

| Step | What it does |
|---|---|
| `packages` | g++, OpenJDK 21, Python 3, Node 22 (NodeSource repository), sqlite3, jq. Every apt signing key (NodeSource, isolate, Caddy) must have the fingerprint written into `install.sh`, or the key is removed and the install stops before apt can trust it. If a repository rotates its key, check the new fingerprint on that project's own site before changing it in `add_repo`. |
| `isolate` | isolate from its upstream apt repository; mounts its box root `/var/lib/isolate` on a 1200 MB tmpfs (so files a program writes count against its memory limit); caps all sandboxes through `isolate.slice` (1100 MB as the base, which the judge's pre-start step raises on a bigger machine, see "Judge sizing"); enables `isolate.service`; makes the tuning below survive a reboot; runs `isolate-check-environment` |
| `testlib` | `testlib.h` (release 0.9.41) into `/usr/local/include` for custom checkers. Downloaded from GitHub at a pinned commit and refused unless its SHA-256 matches the one in the script. Skipped when the installed file already matches. |
| `users` | system users `podium`, `judge` and `podium-backup` (Litestream and the heartbeat, in group podium; D116); adds `judge` to group `isolate` (the isolate binary is executable only by that group) |
| `dirs` | `/var/lib/podium` and `/var/lib/podium/tests` (podium, 750), `/var/lib/podium/db` (podium, group podium, 2770, so Litestream can write; the database files are 660), `/var/cache/podium-judge` (judge, 750), `/etc/podium`; creates `server.env` and `judge.env` from the examples if missing (root, 600), with the absolute VM paths for the database and tests |
| `firewall` | `ufw`: inbound only ssh (the port sshd uses), 80 and 443 (TCP, and UDP for HTTP/3); ssh is allowed before the firewall is switched on. Warns when ssh still accepts passwords (see "Firewall and ssh") |
| `app` | installs both binaries, their systemd units and the alert unit; starts the services only once `server.env` and `judge.env` have no placeholder values left (it names the ones that remain), then waits for `/healthz` and writes `/usr/local/lib/podium/MANIFEST` |
| `swap` | 1 GB swap file, `vm.swappiness=10` |
| `litestream` | Litestream 0.5.16 into `/usr/local/bin`, downloaded from its GitHub release and refused unless its SHA-256 matches the one in the script; `/etc/litestream.yml`; creates `/etc/podium/litestream.env` from the example if missing (root, 600); the `podium-litestream` unit, started only once that file has no placeholder values (see "Backups") |
| `backup` | `rclone` from Ubuntu's archive (podium-check lists the Litestream bucket with it); the nightly backup and restore scripts in `/usr/local/lib/podium`; `/var/backups/podium` (podium, 700); creates `/etc/podium/backup.env` from the example if missing (root, 600); `podium-backup.timer` (about 03:15 UTC) |
| `alerts` | `podium-alert` and `podium-check` in `/usr/local/lib/podium`, the `podium-alert@.service` template, `podium-check.timer` (every 15 minutes); creates `/etc/podium/alert.env` from the example if missing (root, 600). See "Alerts" |
| `caddy` | last on purpose. Skips with a message while `PODIUM_BASE_URL` is a placeholder. Then checks that the host name resolves to this VM (a local address, or the public address the provider's NAT shows, asked once from `checkip.amazonaws.com`) and skips with what to fix when it does not, because Let's Encrypt allows only a few failed attempts an hour. Otherwise installs Caddy and writes `/etc/caddy/Caddyfile` for that host: admin API off, request bodies capped at 33 MB, then restarts Caddy |

Commands besides the steps:

| Command | What it does |
|---|---|
| `sudo ./install.sh upgrade` | installs this release over the running one; see "Upgrade" |
| `sudo ./install.sh rollback` | puts the previous release back; see "Rollback" |
| `sudo ./install.sh verify` | checks the installed system and prints `ok`, `warn` or `FAIL` per item; exits 1 on any `FAIL`. See "Verify the installation" |

The `app` step and every upgrade also install a copy of `install.sh` as `/usr/local/lib/podium/install.sh`, so `verify` and `rollback` work from any folder: `sudo /usr/local/lib/podium/install.sh verify`.

`isolate-check-environment` may warn about simultaneous multithreading, address-space randomisation, transparent huge pages and the core file pattern. These affect timing reproducibility, not safety. The `isolate` step (and `install.sh upgrade`) settles these for good: `/etc/tmpfiles.d/podium-isolate.conf` turns transparent huge pages off at every boot, and `/etc/sysctl.d/91-podium-isolate.conf` sets `kernel.core_pattern=core`, `fs.protected_hardlinks=1` and `kernel.io_uring_disabled=2`. Ubuntu's `apport` rewrites the core pattern at boot (and its crash reports would copy a program's memory to disk), so the step disables it. Address-space randomisation stays on: safety beats timing reproducibility. Simultaneous multithreading is the provider's choice; on a 2-vCPU VM leave it.

### Verify the installation

`sudo ./install.sh verify` reads the system and changes nothing. It prints names, never values.

| Area | Checked |
|---|---|
| Services | `podium-server`, `podium-judge`, `isolate`, the isolate tmpfs, `podium-backup.timer`, `podium-check.timer` active; `podium-litestream` configured and active; `caddy` active once `PODIUM_BASE_URL` is real |
| Endpoints | `/healthz` answers ok; the judge API answers `401` without a token |
| Network | `ufw` active and allowing only ssh, 80 and 443; ports 8080 and 8081 listen on loopback only |
| Configuration | `PODIUM_MODE` is production in both service files; every `/etc/podium/*.env` exists, is root 600 and has no placeholder value (names listed); `PODIUM_ALERT_WEBHOOK` set; `/var/backups/podium` podium 700. Warning: no heartbeat URL |
| Clock | `chrony` or `systemd-timesyncd` active and the clock synchronised: every freeze, end and extension is a clock comparison, so verify fails without it |
| Sandbox host | transparent huge pages off (warning), `kernel.io_uring_disabled = 2` (fail when not 2), `kernel.apparmor_restrict_unprivileged_userns = 1` (warning when not 1), the installed release from `MANIFEST`, compilers and runtimes held (warning when not, see "Holding the compilers") |
| Backup keys | `podium-litestream` runs as `podium-backup`; the database folder is group podium, mode 2770 |

Run it after a fresh install, after every upgrade (the upgrade runs it itself) and before a contest.

The judge unit runs `podium-judge work`, which pulls jobs from the server's judge API. It needs `PODIUM_JUDGE_TOKEN` in both `server.env` and `judge.env` (see "Judge token" below).

## Google Cloud

Podium's production host (V4-26): one Compute Engine VM paid from Google Cloud's free trial credit. Written from the code and from Google's pages as read on 2026-11-01; not yet proven on the VM. The VM is production from its first boot: production mode only, no test data, code only as a release through `install.sh upgrade`.

| Piece | Setting |
|---|---|
| Machine | `e2-standard-2` (2 vCPU, 8 GB) in `asia-south1` (Mumbai), close to the students |
| Image | Ubuntu 24.04 LTS, x86/64, not Minimal |
| Disk | 30 GB Balanced persistent disk, deletion rule "Keep disk"; a daily snapshot schedule kept 7 days |
| Address | a static external IPv4 (an ephemeral one changes on every stop and start) |
| Protection | deletion protection on; no service account on the VM; project-wide SSH keys blocked, so only your key opens it |
| Cloud firewall | keep the default ssh, http and https rules, add udp 443 for HTTP/3, delete the rdp rule. `install.sh firewall` opens the same ports in ufw; a port must be open in both |
| Release | `make release VERSION=vX.Y.Z` (amd64); isolate comes from its apt repository |
| Budget | a budget alert at $300 that counts spending before the credit, with alerts at 25, 50, 75, 90 and 100 percent |

The public address is one of three:

| Option | Address | HTTPS | Notes |
|---|---|---|---|
| Your own domain (recommended) | `https://podium.<domain>` | Caddy, Let's Encrypt (`install.sh caddy`) | A record to the static IP, TTL 300, DNS only. Never Cloudflare's proxy: every student would share its addresses, so per-address sign-in limits lock out a classroom, and the event stream gets another buffer. Turn on auto-renew |
| DuckDNS | `https://<name>.duckdns.org` | Caddy, Let's Encrypt | free; the name depends on a hobby service |
| Tailscale Funnel | `https://podium.<tailnet>.ts.net` | Tailscale | no inbound port but ssh. HTTP mode only (`tailscale funnel --bg 8080`), which sets `X-Forwarded-For` to the visitor and replaces a forged one; never `--tcp`, which makes every student look like the VM itself. `install.sh caddy` skips itself and `install.sh verify` reports `FAIL caddy`, the one expected failure. Disable the machine's key expiry |

Backups:

| Copy | Where | Why |
|---|---|---|
| Litestream | Backblaze B2 ("Set up the bucket"), **required** here | the trial's end stops the whole Google account; B2 is the copy that survives it |
| Offsite nightly (optional) | a Cloud Storage bucket in the same project, `PODIUM_OFFSITE_ENDPOINT=https://storage.googleapis.com`, `PODIUM_OFFSITE_REGION=asia-south1`, an HMAC key of a service account that holds only Storage Object Creator and Storage Object Viewer on that bucket, lifecycle rule "delete after 30 days" | holds the test files, which Litestream does not. Not yet proven: rclone's S3 mode against Cloud Storage's interoperability API; the first manual `systemctl start podium-backup` is the test. It dies with the Google account, so also pull the nightly copy to your own machine |
| Disk snapshots | Compute Engine, daily, 7 days | the fastest way back from a broken install; not a replacement for Litestream |

The trial is $300 for 90 days, whichever ends first. This setup costs about $69 a month (about $207 over the trial). When the trial ends Google stops the VM and keeps the disk, snapshots and buckets for 30 days; upgrade to a paid account, move to another host ("Restoring onto a new VM" in `docs/RUNBOOK.md`, from B2), or shut down. Decide 15 days before the end date.

The rebuild drill and the load test never run on the production VM. Snapshot its disk and boot a throwaway clone with a network tag that a firewall rule denies all outbound traffic, so its copies of production's secrets cannot write to the production bucket, fire production's alerts or take over its Tailscale identity; disable Litestream, the timers, Caddy and Tailscale on the clone before lifting the rule.

### Rebuild after the VM is gone

1. Create the VM again (the table above), reserve a new static IP, and point the domain's A record at it.
2. Copy the release and install: `sudo ./install.sh`.
3. Put the five env files back in `/etc/podium/` (root, mode 600) from the owner's copy.
4. `sudo systemctl stop podium-server podium-litestream`, then restore the test files and last night's database: from the offsite bucket with `sudo /usr/local/lib/podium/podium-restore offsite /var/tmp/night`, or, if the Google account is gone with that bucket, unpack the newest nightly copy pulled to the owner's machine into `/var/tmp/night`. For a newer database (up to 10 s before the VM went), restore it from Litestream with those test files: `sudo /usr/local/lib/podium/podium-restore litestream /var/tmp/restore /var/tmp/night/tests`. Put the result in place as in `docs/RUNBOOK.md`, "Restoring from a backup".
5. `sudo ./install.sh app caddy`, then `sudo ./install.sh verify`.

`docs/RUNBOOK.md`, "Restoring onto a new VM", is the same procedure as a timed drill.

## Verify the sandbox on the VM

After installing, and after every isolate, kernel or compiler upgrade, run the self-test. It needs no Go toolchain and changes nothing:

```sh
sudo systemctl stop podium-judge
sudo -u judge env PODIUM_JUDGE_CACHE_DIR=/tmp podium-judge selftest
sudo systemctl start podium-judge
```

It prints `PASS` or `FAIL` for a hello world in each of the four languages, then for each of the 24 hostile programs (the hello worlds run first since v2.1.1, so every runtime is in the file cache; the 100-thread Node program may end in a time-limit stop, which is contained, PF-19), then, with `PODIUM_JUDGE_PCH=on` and `PODIUM_JUDGE_JAVA_CDS=on` (both on by default), one line for the precompiled header and one line for the Java class archive, then `PASS: all 30 programs` (29 with one off, 28 with both off) and exit 0, or the count that failed and exit 1. A missing, stale or wrongly owned header or Java archive is a failure here, although the running judge only logs a line and compiles normally: run `sudo podium-judge pch build` or `sudo podium-judge cds build` and test again. Do not judge on the host until it passes. Stopping the worker first keeps the test's box out of the worker's memory budget; it uses box 80, clear of the lanes.

For the timing tables as well, with the worker stopped (calibrate has its own memory budget and must not overlap the worker's boxes):

```sh
sudo systemctl stop podium-judge
sudo -u judge podium-judge calibrate
sudo systemctl start podium-judge
```

It runs the same hostile programs (fork bomb, 2 GB allocation, endless loop and output, host files `/etc/hostname`, `/etc/passwd`, `/proc/1/environ` and `/var/lib/podium`, network, compile bomb, Java and Python memory, Node threads, symlink and FIFO tricks on the output file, filling `/tmp`, 1,500 nested directories, `io_uring_setup`, `unshare(CLONE_NEWUSER)`, `/dev/shm` across boxes and a 60 MB compiled binary) and prints timing tables. It exits non-zero if any program escapes its limits. Do not run contests until it passes.

On a development machine, `make sandbox-test` runs the same suite plus the validation acceptance test: it validates the three example packs in `problems/` on real isolate, breaks one expected output and checks that validation fails naming that test, and checks that a hostile custom checker is contained. `tools/sandbox-test.sh` copies the `-examples` directory into its private work folder before switching to the judge user, so examples inside a private home directory remain readable. It removes the copy on exit.

## Run modes

Both services read `PODIUM_MODE`. A missing value means `production`, so a forgotten setting is strict, never lax.

| | `testing` | `dev` | `production` (default) |
|---|---|---|---|
| Use it for | trying podium, automated end-to-end tests, demos on your own machine | local work with real Google sign-in | the VM |
| Sign-in | a form: any email, any role, no password | Google | Google |
| Google client | not read | required | required |
| `PODIUM_BASE_URL` | optional, default `http://localhost:5173`, must be a localhost address | required, http allowed | required, must be `https` |
| `PODIUM_LISTEN` | must be loopback | any | must be loopback |
| `PODIUM_OWNER_EMAIL` | optional, default `owner@podium.test` | required | required |
| `PODIUM_SESSION_SECRET` | optional, random for each run | required | required |
| `PODIUM_JUDGE_TOKEN` | optional, public testing token when empty | optional, public testing token when empty | required, testing token refused |
| Banner in the web app | "Testing mode: sign-in is off..." on every page | none | none |

Testing mode lets anyone who can reach the server sign in as an owner, which is why the server refuses to start in that mode unless both the base URL and the listen address are on this machine. The public testing judge token is in the source code; it pairs a local server and judge without setup, the judge API only ever listens on loopback, and production refuses it.

Testing mode refuses any request whose `Host` is not localhost, 127.0.0.1 or [::1], and any request carrying `X-Forwarded-For`, `Forwarded`, `X-Real-IP` or `X-Forwarded-Host`, so Caddy in front of it never works. Test sign-in also needs an `Origin` equal to the base URL. The server stores the mode it last ran in; when it starts in a different mode it ends every session, and when the new mode is dev or production it makes every admin and owner without a linked Google account a student again (except `PODIUM_OWNER_EMAIL`), logging `run mode differs from the database's last start` with the counts. Roles granted to people who have not yet signed in with Google are among them: grant them again.

## Run locally without any keys

`make dev-test` starts the whole stack in testing mode: no Google client, no secrets, no `.env` file.

| Part | Where |
|---|---|
| `podium-server` | `127.0.0.1:8080`, judge API on `127.0.0.1:8081` |
| `podium-judge work` | 2 lanes, pulling from the judge API with the testing token |
| Vite dev server | http://localhost:5173, proxies `/api` and `/healthz` to the server |
| State (database, tests, judge cache) | `/var/tmp/podium-dev` in Linux (WSL2 on Windows); set `PODIUM_DEV_STATE` to move it |
| CPUs | all; `PODIUM_DEV_CPUS` (a `taskset` list such as `0-1`) pins both services, to measure as on the 2-vCPU VM. A development override only, never set on the VM |

How it runs:

- It cross-compiles both binaries for Linux and runs `tools/dev-stack.sh` as root (through WSL2 on Windows, `sudo` on Linux). The script drops to the `podium` user for the server and the `judge` user for the worker, as on the VM. Vite runs natively and reaches the server through WSL2's localhost forwarding.
- State stays outside the repository because SQLite's WAL needs a local Linux filesystem, not `/mnt/<drive>`. Delete `/var/tmp/podium-dev` to start again from an empty database.
- Prerequisite, once: the judge setup in WSL2 (`deploy/install.sh packages isolate testlib users`, see `README.md`).
- Ctrl+C stops everything.

Signing in: open http://localhost:5173, enter any email, an optional name and a role (Student, Organiser, Admin or Owner), and choose "Sign in for testing". Signing in again with the same email changes that person's role. `owner@podium.test` (or `PODIUM_OWNER_EMAIL` if set) is always an owner. Every page shows the testing-mode banner so nobody mistakes the stack for a real contest.

Live browser tests: with `make dev-test` running and the three example packs imported and validated (zip each folder in `problems/` and use "Import pack"), run `npm run test:live` in `web/`. It signs in from the form, opens Problems and reads a real validation report through Vite's proxy, with nothing mocked. It reuses the Vite server on port 5173, because the testing-mode base URL is `http://localhost:5173` and the cross-site check refuses any other origin.

A second stack beside your own, for example for a walkthrough or a live run that must not touch yours, uses other ports and its own state. These are development overrides, never set on the VM:

| Variable | Read by | Example |
|---|---|---|
| `PODIUM_DEV_STATE`, `PODIUM_LISTEN`, `PODIUM_JUDGE_LISTEN` | `tools/dev-stack.sh` | `/var/tmp/podium-walk`, `127.0.0.1:8097`, `127.0.0.1:8098` |
| `PODIUM_BASE_URL` | `tools/dev-stack.sh`, passed to the server | `http://localhost:5187` |
| `PODIUM_DEV_API` | `web/vite.config.ts`, the proxy target | `http://127.0.0.1:8097` |
| `PODIUM_LIVE_PORT` | `web/playwright.live.config.ts` | `5187` |

Start the stack with those variables (in WSL2: `PODIUM_DEV_STATE=... PODIUM_LISTEN=... PODIUM_JUDGE_LISTEN=... PODIUM_BASE_URL=... bash tools/dev-stack.sh server/bin/linux` as root), Vite with `PODIUM_DEV_API=... npx vite --port 5187 --strictPort`, and the live tests with `PODIUM_LIVE_PORT=5187 npm run test:live`. Both stacks share isolate's boxes 0 and 1, so judge on one at a time: a box in use by the other judge fails the submission with a judge error, and "Judge again" on the console repeats it.

## Configuration

All configuration comes from environment variables. On the VM they live in `/etc/podium/server.env` and `/etc/podium/judge.env` (root-owned, mode 600), read by systemd through `EnvironmentFile=`. Locally they live in `server/.env` and `judge/.env`, which git ignores. Each service checks every variable before opening a port and exits with a message naming what is missing and which file to fix. Logs show each variable as `set`, `default` or `missing`, never its value.

### podium-server (`/etc/podium/server.env`)

Listed in the order the server reads them. The testing, dev and production columns say what each run mode needs.

| Variable | testing | dev | production | Default | Purpose |
|---|---|---|---|---|---|
| `PODIUM_MODE` | | | | `production` | `testing`, `dev` or `production` (see "Run modes"). |
| `PODIUM_BASE_URL` | optional | required | required, https | testing: `http://localhost:5173` | Public URL students open, for example `https://contest.example.edu`. Scheme and host only. Used for sign-in redirects, cookie flags (`https` makes the session cookie `Secure` and `__Host-` prefixed), the cross-site check and the Caddy host. |
| `PODIUM_LISTEN` | loopback only | optional | optional, loopback only | `127.0.0.1:8080` | Address the HTTP server binds; Caddy proxies to it. Production refuses any address that is not loopback: Caddy is the only public listener, and the server trusts `X-Forwarded-For` only from a loopback peer (see "Behind Caddy"). |
| `PODIUM_JUDGE_LISTEN` | optional | optional | optional | `127.0.0.1:8081` | Address of the judge worker API. Must be loopback in every mode and differ from `PODIUM_LISTEN` (see "Judge API listener"). |
| `PODIUM_DB_PATH` | optional | optional | optional | `data/podium.db` | SQLite file. On the VM use `/var/lib/podium/db/podium.db`. |
| `PODIUM_TESTS_DIR` | optional | optional | optional | `data/tests` | Test files and program sources by SHA-256. On the VM use `/var/lib/podium/tests`. |
| `PODIUM_BACKUP_DIR` | optional | optional | optional | `/var/backups/podium` | The nightly backups' folder, the same as in `backup.env`. The server only reads the time of the newest backup from its `latest` link, for the Dashboard's Live tab. |
| `PODIUM_OWNER_EMAIL` | optional | required | required | testing: `owner@podium.test` | Your Google account. Always an owner and always on the sign-in list (the server puts it back at every start). It is never shown as the site contact: enter that in Settings, Organisation (Site contact email). The recovery path if every other owner is removed or the list locks you out. |
| `PODIUM_SESSION_SECRET` | optional | required | required | testing: random per run | At least 32 random characters (`openssl rand -base64 48`). Signs the sign-in state cookie. Changing it only interrupts sign-ins in progress. Secret. |
| `GOOGLE_CLIENT_ID` | not read | required | required | | OAuth client ID from the Google Cloud console (see below). |
| `GOOGLE_CLIENT_SECRET` | not read | required | required | | That client's secret. Secret. |
| `PODIUM_JUDGE_TOKEN` | optional | optional | required | testing and dev: the public testing token | Shared token for the judge API, at least 32 characters (`openssl rand -hex 32`). The same value goes in `judge.env`. Production refuses the testing token. Secret. |
| `PODIUM_LOG_LEVEL` | optional | optional | optional | `info` | `debug`, `info`, `warn` or `error`. |
| `PODIUM_AI_PROMPT_FILE` | optional | optional | optional | built-in rules | Path to a UTF-8 text file, at most 16 KB, that replaces the AI wizard's authoring rules (see "Custom wizard prompt"). A missing, empty, oversized or non-UTF-8 file stops the server at start-up with a message naming the variable and the path. |
| `PODIUM_QUEUE_END_ORDER` | optional | optional | optional | `on` | `on` or `off`. On: a Run whose author's own contest time is over (the contest's close plus that student's extension) waits behind every graded submission, and a practice Run is queued at practice priority. No Run is cancelled; each still gets its result, later. Off: Runs queue as they did before v2.1.0 (new practice Runs go back to the Run priority; practice Runs already queued keep their practice priority until they are judged). Leave it on; it exists so a test session can compare the two orders. |
| `PODIUM_CPU_PROFILE` | optional | not allowed | not allowed | none | Path of a file a CPU profile of the server is written to, from start to shutdown (see "CPU profile and CPU sample line"). Testing mode only: in any other mode the server refuses to start while it is set, with a message naming the variable. The file is created with mode 0600; a path that cannot be written stops the server at start-up. An existing file is overwritten and a symbolic link is followed, which is acceptable for a testing-mode setting read from the environment only. |
| `PODIUM_STANDINGS_ENCODE_ONCE` | optional | optional | optional | `off` | `on`, `1` or `true` encodes a board's labels and rows once per board version and splices them into each standings response; `off`, `0`, `false` or empty builds each response as before. The bytes sent are the same either way. Leave it off unless a profile shows the server spending its time encoding standings. Read once at start-up. With it on, each contest that is not archived keeps up to two encoded boards (full and frozen) in memory for as long as its board is cached, about 270 KB each at 700 students and 5 problems (measured on a laptop). |

The AI wizard's provider key is deliberately not a variable: an admin pastes it in the web app and the server holds it in memory only (see "AI wizard keys").

### Google sign-in

Needed in dev and production mode only.

1. In the [Google Cloud console](https://console.cloud.google.com/), create or pick a project, then open APIs and Services, OAuth consent screen. For a college Google Workspace choose "Internal" (only your domain's accounts can sign in); otherwise "External", and add the scopes `openid`, `email`, `profile`.
2. Credentials, Create credentials, OAuth client ID, application type "Web application".
3. Authorised redirect URI: `<PODIUM_BASE_URL>/api/auth/google/callback`, for example `https://contest.example.edu/api/auth/google/callback`. For local work add `http://localhost:5173/api/auth/google/callback` too.
4. Put the client ID and secret in `server.env` and restart the server.

**The OAuth app's publishing status must be "Internal" or "In production", never "Testing".** In Testing, Google lets only the test users you list sign in (at most 100) and the sign-ins expire after 7 days, so most students would be refused on contest day. Check it under APIs and Services, OAuth consent screen (Google Auth Platform, Audience):

| Status | Use it when | Notes |
|---|---|---|
| Internal | the college runs Google Workspace and the project belongs to that Workspace | only accounts of that Workspace can sign in; no Google review. The usual choice |
| In production (External) | students sign in with accounts outside one Workspace | choose "Publish app". With only `openid`, `email` and `profile` Google does not require a verification review, but the consent screen shows the app name you set |
| Testing | never on the VM | 100 listed test users, 7-day sign-ins |

The real-domain sign-in drill (a non-owner student account on the sign-in list signing in over HTTPS and submitting) is the proof; it is one of the drills in `docs/RUNBOOK.md`, "Proving the safety net".

Who can sign in: anyone whose verified Google email is on the list of people in the Dashboard, People (V4-15), and is not disabled; `PODIUM_OWNER_EMAIL` is always on it.

Adding people for a contest or a test run: in the Dashboard, People, paste the addresses from your sign-up form into Add people (commas, spaces and new lines all separate them), choose Check the addresses, read the three counts (new, already on the list, not an address), then Add N people. Everyone added is a student; give organiser, admin or owner on their row. Send them the site's address. If someone signs in with a different Google address than the one on the form, they see "Your email is not on the list for this site" and their address appears under Refused sign-ins: choose Let in. When the run is full, close sign-in on the Sign-in tab; people already signed in stay.

Gmail addresses match however their dots are placed. A refused address is kept (the 500 most recent) so an owner or an admin can let it in with one click. Removing someone who signed in disables the account and ends their sessions at once.

`PODIUM_BASE_URL` must be just the scheme and host (no path); podium runs at the root of its own host name.

### Sessions and shared lab PCs

- The session cookie has no expiry, so the browser forgets it when it closes. The server ends every session 12 hours after sign-in, however much it is used (a constant, `auth.SessionTTL`; there is no variable for it), and at sign-out. That is the default for every role.
- Keep people signed in (v2.1.0). An owner can change this per role on the Dashboard, Staying signed in tab, owners only (no variable and no restart; the setting is one row of `settings`, key `keep_signed_in`, read on every request from a cache that a save clears). A kept session's cookie has a `Max-Age` and the session ends after 1 to 365 idle days (or 400 days with "Only when they sign out"), its expiry moving forward on use at most once an hour. Kept sessions have no absolute lifetime cap (sliding idle expiry only); end them manually from the Dashboard or by switching the role to "Nobody". Switching a role to "Nobody" ends that role's kept sessions at once. Every save is a `keep_signed_in_changed` row in the Audit tab (a save that changes nothing writes no audit row). Keep lab computers on "Nobody"; "Everyone" for admins or the owner lets whoever sits down next act as them until sign-out. The hourly sweep deletes kept sessions that were idle too long. Every session the server ends also drops its AI provider keys from memory.
- Google sign-in asks Google for a sign-in from the last 5 minutes (`prompt=select_account`, `max_age=300`) and refuses an ID token whose `auth_time` is older than 5 minutes, so the previous student's Google session on a lab PC is not one click away.
- In labs, give each slot a browser guest profile, or a kiosk profile that is wiped on exit, and ask students to sign out of Podium and of Google before they leave.
- To sign someone out everywhere (a lost laptop, a PC left signed in), use the Dashboard, Sign-in tab, End sessions. Disable account also stops them signing in until an admin or an owner enables it. Both act at once on requests; open live updates stop within 25 s. `POST /api/admin/accounts/reset-google` is no longer the only kill switch.

### Recovering access

If you are locked out (every owner removed, or your own row removed or disabled), set `PODIUM_OWNER_EMAIL` to your address and restart: that account is put back on the sign-in list, enabled and an owner, at start-up. Sessions can be ended for everyone with `sqlite3 /var/lib/podium/db/podium.db "DELETE FROM sessions"`.

Each account is linked to the Google account that first signed in with it. If someone sees "This email is linked to a different Google account" after their address legitimately moved to a new Google account, reset the link in the Dashboard, Sign-in tab ("Reset Google link", owners only). If that someone is you, the configured owner, use `sqlite3 /var/lib/podium/db/podium.db "UPDATE users SET google_sub = NULL WHERE email = 'you@college.edu'"`.

### podium-judge (`/etc/podium/judge.env`)

Listed in the order the judge reads them, with the same mode columns. `podium-judge calibrate` reads only `PODIUM_ISOLATE_PATH`, `PODIUM_JUDGE_LANES`, `PODIUM_JUDGE_CACHE_DIR` and `PODIUM_LOG_LEVEL`; `podium-judge size` (the pre-start step) reads the lane, budget and box base settings.

| Variable | testing | dev | production | Default | Purpose |
|---|---|---|---|---|---|
| `PODIUM_MODE` | | | | `production` | As on the server. |
| `PODIUM_SERVER_URL` | optional | optional | optional | `http://127.0.0.1:8081` | The server's judge API (its `PODIUM_JUDGE_LISTEN`) as a URL with no path. For a remote judge, the local end of the tunnel. Production refuses a plain `http` address that is not loopback, since the token travels in every request. |
| `PODIUM_JUDGE_TOKEN` | optional | optional | required | testing and dev: the public testing token | The server's `PODIUM_JUDGE_TOKEN`. Production refuses the testing token. Secret. |
| `PODIUM_ISOLATE_PATH` | optional | optional | optional | `/usr/bin/isolate` | The isolate binary. |
| `PODIUM_JUDGE_LANES` | optional | optional | optional | one per vCPU | Sandboxes judged in parallel (1 to 16). Left out, the judge runs one lane per vCPU and sizes its memory to the machine (see "Judge sizing"). A value above the machine's vCPUs is refused at start. Lane n uses isolate box `PODIUM_JUDGE_BOX_BASE` + n; a judge that finds its box busy waits up to about 4 s and then fails the job as a judge error. |
| `PODIUM_JUDGE_MEMORY_BUDGET_MB` | optional | optional | optional | chosen from the machine's memory | Memory in MB the sandboxes may hold at once, 1024 to 1048576 (a smaller budget would let the slice kill a correct Java run). Left out, the judge uses the sizing table in "Judge sizing" (1,024 MB on 2 GB, about 3,900 MB on 8 GB, at most 4,096 MB). The pre-start step sets the sandbox slice's cap to this plus 76 MB. A value below 1,024 MB or above half the machine's memory less 196 MB is refused at start, naming the variable, the value and the limit. |
| `PODIUM_JUDGE_BOX_BASE` | optional | optional | optional | `0` | First isolate box id (0 to 984). Give a second judge on the same host a base past the first one's boxes, so neither cleans up or waits on the other's; the boxes must keep clear of box 80, which `selftest` and `calibrate` use. |
| `PODIUM_JUDGE_CACHE_DIR` | optional | optional | optional | `/var/cache/podium-judge` | Downloaded tests and sources, per-job work files and compiled programs (see "Judge cache"). |
| `PODIUM_JUDGE_BLOB_CACHE_MB` | optional | optional | optional | `2048` | Cap on `blobs/` in the cache directory, in MB, 64 to 1048576. Above it the least recently used files no running job holds are removed after each job. Keep it above the largest problem's tests (every test of a problem is fetched to validate it). |
| `PODIUM_JUDGE_ASYNC_REPORTS` | optional | optional | optional | `off` | `on` or `off` (v2.1.0, J6). Off: the judge sends each test's result and waits for the server's answer before the next test. On: results go to a queue and one sender posts whatever has piled up while its last post was in flight, in batches of at most 256 KB; the last results travel in the final report; the queue holds at most 1 MB, above which the next test waits. The protocol and the server do not change. It stays off: the test VM session of 2026-11-14 (2 vCPUs, 8 GB) found report time was 0.6 percent of a job's wall time in the rush, and the rule needs at least 10 percent with the jobs no slower (`loadcompare -change j6`). Switch it on only to repeat that measurement, for example on a judge far from its server. A bad value stops the judge at start. With it on, `report_ms` in the timing line counts time overlapped with tests, so read the share from a run with it off. |
| `PODIUM_JUDGE_PCH` | optional | optional | optional | `on` | `on` or `off` (v2.1.0, J5). On: student C++ is compiled with a precompiled `<bits/stdc++.h>` from `/usr/local/lib/podium-pch` (see "Precompiled header"). The judge checks the files and runs one probe compile at start, and if either fails it logs one line and compiles normally, so the setting never stops the judge. It is on by default because the test VM session of 2026-11-14 (2 vCPUs, 8 GB) showed the compile wall of the heavy C++ programs dropping from 2,797 ms to 829 ms with identical verdicts (`loadcompare -change j5`, three runs a side). A bad value stops the judge at start. |
| `PODIUM_JUDGE_JAVA_CDS` | optional | optional | optional | `on` | `on` or `off` (v2.2.7, stages A to C). On: student Java 21 code is compiled with a javac AppCDS class archive from `/usr/local/lib/podium-java-cds/javac.jsa` (see "Java class archive"). At start the judge checks ownership and permissions and runs one probe compile under `-J-Xshare:on`; on failure it logs `Java CDS off: archive unusable, run sudo podium-judge cds build` and compiles without it. On by default after WSL2 isolate benchmarks showed single compile median falling 32.05 percent (427.50 ms to 290.50 ms) and queued p95 falling 30.80 percent (961.00 ms to 665.00 ms) with byte-identical `.class` files. A bad value stops the judge at start. |
| `PODIUM_LOG_LEVEL` | optional | optional | optional | `info` | As above. |

### Precompiled header

Most of a small C++ program's compile time is GCC reading the standard library for `#include <bits/stdc++.h>`. With `PODIUM_JUDGE_PCH=on` the judge gives the C++ compile `-I /usr/local/lib/podium-pch`, which holds `bits/stdc++.h.gch`, that header already parsed, and a one-line `bits/stdc++.h` (`#include_next <bits/stdc++.h>`). GCC needs the second file when it finds the precompiled one but may not use it, for example when a program includes the header twice; without it that compile fails with "No such file or directory". The real header stays where the system keeps it; the directory is not `/usr/include`, which apt owns.

| Topic | How it works |
|---|---|
| Build | `sudo podium-judge pch build` (also `-dir DIR`), run by `install.sh` on a fresh install and on every upgrade, with the judge stopped. It compiles a one-line file that includes the system's `<bits/stdc++.h>` with the options of the C++ compile command (`-O2 -std=gnu++17 -pipe -static`), so GCC accepts the result; the options come from the same table the compile uses, so they cannot drift apart. A build that fails is a warning at install, not a stop. After an apt upgrade of g++, rebuild it: until then GCC ignores the old file and compiles normally. Run it by hand, or `install.sh app` on an installed machine, outside a contest: the build is one full compile of the standard library headers and the judge is not stopped for it. |
| Who owns it | Built by root, owned by root, not writable by the group or others. The judge refuses to use a directory, `bits` folder or file that is owned by another user or writable by anyone but its owner. Nothing a student controls reaches the build. |
| In the sandbox | The directory is added to the C++ compile's isolate rules as a read-only mount (`--dir=/usr/local/lib/podium-pch:maybe:noexec`; `maybe` so a missing directory is skipped, not an error, and `noexec` so nothing in it can be run). Only the compile sees it; a test run never does. The hostile suite writes, replaces, deletes and truncates the header from inside a box and gets "Read-only file system" for each. |
| When GCC uses it | Only when `#include <bits/stdc++.h>` is the first include and no macro defined before it conflicts with the header (for example `#define _GLIBCXX_DEBUG`), and no pragma comes first. In every other case GCC reads the real header, and the program compiles and behaves the same. A program that does not include it compiles to the same binary with or without the setting. |
| Checks | At start the judge checks ownership and permissions and runs one probe compile in lane 0's box with the exact student command plus `-Winvalid-pch -H`; it proceeds only if GCC reports loading the file (`! ...stdc++.h.gch`). `podium-judge selftest` with `PODIUM_JUDGE_PCH=on` runs the same probe and prints `PASS precompiled header` or the reason GCC gave (a flag mismatch shows as "not used because ..."). CI builds the header and runs that selftest. |
| If the file is damaged | A truncated or corrupt file makes GCC stop with "while reading precompiled header". The judge compiles that program again without the header and logs one line (once); the student sees no error. When the compile without the header succeeds, the judge compiles its own one-line program with the header; only if that fails with the same "while reading precompiled header" text does it stop using the header until it is restarted (a probe that times out under load leaves the header on and is not trusted as a pass, v2.1.1), so a header that breaks during a contest does not double every compile. A student's program cannot switch the header off: it can print GCC's text itself, but the judge's own program then compiles and the header stays on (a pass is trusted for one minute, so repeating this costs no further checks). Rebuild with `sudo podium-judge pch build`. |
| Rollback | A rollback leaves the directory in place. The previous judge never looks at it. |
| Disk and memory | The file is 97 MB (101,614,001 bytes with g++ 13.3 on Ubuntu 24.04); the build takes about 4 s and peaks near 320 MB, which is why it runs with the judge stopped. A compile with the header used less memory, not more (laptop, WSL2, `/usr/bin/time -v`, three runs each): a small program 195 MB without, 139 MB with; a template-heavy one 335 MB without, 287 MB with. The compile limit is 512 MB. Compile wall: 1.6 s to 0.7 s for the small program and 4.7 s to 3.5 s for the heavy one on that laptop. On the test VM (2 vCPUs, 8 GB, the production machine type, 2026-11-14) the compile wall of the heavy C++ programs fell from 2,797 ms to 829 ms. |

### Java class archive

Most of a small Java program's compile time is `javac` loading its own classes from the JDK module image. With `PODIUM_JUDGE_JAVA_CDS=on`, the judge passes `-J-XX:SharedArchiveFile=/usr/local/lib/podium-java-cds/javac.jsa -J-Xlog:cds=off -J-Xlog:cds+dynamic=off` to `javac` so the JVM maps those classes directly from an AppCDS archive built once at install time. Student runtime execution (`java`) is unchanged and continues to use the JDK default archive.

| Topic | How it works |
|---|---|
| Build | `sudo podium-judge cds build` (also `-dir DIR`), run by `install.sh` on fresh install and every upgrade, with the judge stopped. It compiles an embedded representative Java training program with the same `-J-Xmx256m -J-XX:+UseSerialGC -J-XX:TieredStopAtLevel=1` flags as student compiles plus `-J-XX:ArchiveClassesAtExit`, then atomically renames `javac.jsa` into `/usr/local/lib/podium-java-cds`. A failed build warns and never stops install or upgrade. Rebuild with `sudo podium-judge cds build` after a manual OpenJDK upgrade (OpenJDK 21 is on `apt-mark hold` on production, so unattended upgrades never change it). |
| Who owns it | Built by root, owned by root (`0755` directory, `0644` file), not writable by group or others. Both build and startup checks use `os.Lstat` to reject symbolic links and wrong owners. Nothing a student controls reaches the build. |
| In the sandbox | Mounted into Java 21 compiles only as `--dir=/usr/local/lib/podium-java-cds:maybe:noexec` (read-only, no execution). Never mounted into C++ compiles or test runs. |
| Checks | At judge start and `calibrate` (when `PODIUM_JUDGE_JAVA_CDS=on`), the judge checks ownership/permissions and runs one probe compile inside isolate with `-J-Xshare:on`. Start logs exactly one of three lines: `Java CDS on`, `Java CDS off`, or `Java CDS off: archive unusable, run sudo podium-judge cds build`. `podium-judge selftest` runs the same check and prints `PASS Java class archive: javac loads it with the student compile command`. |
| If the archive is damaged or stale | The JVM ignores an unusable archive and compiles normally with exit 0; `-J-Xlog:cds=off -J-Xlog:cds+dynamic=off` keeps CDS warnings out of student compile output. At the next judge restart the start probe logs the rebuild command. |
| Rollback | A rollback leaves `/usr/local/lib/podium-java-cds` alone; older judges ignore it. To disable without rolling back, set `PODIUM_JUDGE_JAVA_CDS=off` in `/etc/podium/judge.env` and restart `podium-judge`. |
| Disk and memory | Measured in WSL2 Ubuntu 24.04 inside isolate (OpenJDK 21.0.13.1, not production): `javac.jsa` is 10.9 MB (11,390,976 bytes), build takes 1.25 s at 110.4 MB peak RSS. Single compile median dropped from 427.50 ms to 290.50 ms (32.05 percent), peak isolate `CgMemKB` dropped from 41.2 MB to 38.6 MB, and 4-way queued `lock_wait + compile_wall` p95 dropped from 961.00 ms to 665.00 ms (30.80 percent) with byte-identical `.class` files. |

### Judge sizing

The judge sizes itself to its machine. The same function, `Size(vCPUs, memory)` in `server/internal/sizing`, is asked twice: by the root pre-start step of `podium-judge.service` (`reset-boxes`, which runs `podium-judge size`) and by the worker when it starts. The pre-start step resets that many boxes and sets two caps for this boot with `systemctl set-property --runtime`: the memory cap of `isolate.slice` (all sandboxes together) and the memory cap of the `podium-judge` unit. Runtime properties disappear at reboot and the step sets them again at every start. The worker then checks the cap it finds on the slice and refuses to start, naming both numbers, if the slice allows less than its budget needs.

| Setting | Rule |
|---|---|
| Lanes | one per vCPU, at most 16 (on Google Cloud E2 a vCPU is one hyperthread; the calibration was done with two lanes on two hyperthreads, so one lane per vCPU keeps timing as calibrated) |
| Memory budget | half the memory less 196 MB, at least 1,024 MB and at most 4,096 MB. Under about 2,950 MB of memory the machine cannot hold the largest single run (1,280 MB), so it keeps 1,024 MB. |
| Sandbox cap | the budget plus 76 MB, for box files and runtime overhead the budget does not count |
| Judge unit cap | 128 MB per lane; `LimitNOFILE=65536` (so isolate's recursive cleanup handles nested directories without stopping the lane); compiled artifacts above 16 MB fail compilation with "The compiled program is larger than 16 MB." instead of copying into test boxes |

Sandboxes get just under half the memory. The rest is for the server, Litestream, Caddy, the operating system, the tmpfs the boxes live on and the judge unit. The machine's memory is read from `/proc/meminfo` and rounded up to the next 512 MB, so a VM sold as 8 GB that shows 7.7 GiB counts as 8 GB.

Memory budget and sandbox cap by memory (the lanes do not change them):

| Memory | Budget | Sandbox cap |
|---|---|---|
| 2 GB | 1,024 MB | 1,100 MB |
| 4 GB | 1,852 MB | 1,928 MB |
| 8 GB | 3,900 MB | 3,976 MB |
| 16 GB | 4,096 MB | 4,172 MB |

Lanes and judge unit cap by vCPUs (memory does not change them):

| vCPUs | Lanes | Judge unit cap |
|---|---|---|
| 1 | 1 | 128 MB |
| 2 | 2 | 256 MB |
| 4 | 4 | 512 MB |
| 8 | 8 | 1,024 MB |

A 2 GB machine with 2 vCPUs is exactly today's judge: two lanes, a 1,024 MB budget, a 1,100 MB slice and a 256 MB unit. The files in `deploy/` keep those values as the base (`isolate.slice.d/podium.conf`, `MemoryMax=256M`), and the pre-start step overrides them on a bigger machine. A Java run on a problem with the largest memory limit (1,024 MB) is given 1,280 MB, more than a 2 GB machine's 1,100 MB slice, so on that machine such a run can still be killed for memory; a machine with 4 GB or more holds it.

**What never follows the machine.** The lock that lets one g++, javac or java run at a time, each language's time factor and memory overhead, the compile limits, the wall-time formula and a problem's own limits are the same on every machine. A resize must not change the conditions a verdict is judged under; only the number of lanes and the memory they share change.

**Values set by hand win.** A hand-set budget under 1,024 MB is refused (the smallest `Size` gives; a smaller slice cap could let the slice kill a correct Java run). A `judge.env` made from an older example has `PODIUM_JUDGE_LANES=2` in it, which pins two lanes whatever the machine; empty the value to let the judge follow the vCPUs. `PODIUM_JUDGE_LANES` and `PODIUM_JUDGE_MEMORY_BUDGET_MB` replace the formula for that one number (the caps follow the budget and the lane count). The judge refuses to start, naming the variable, the value and the limit, when a lane count is above the machine's vCPUs or a budget is above half the memory less 196 MB. If the cap on the slice is lower than the budget plus 76 MB (for example the pre-start step could not set it), the worker refuses to start with "the sandbox slice allows N MB but this judge needs M MB".

**The start line.** `journalctl -u podium-judge -n 50 | grep "starting podium-judge"` shows what the judge chose: `lanes`, `budget_mb`, `sandbox_cap_mb` (the cap it found on the slice, or `none` or `unknown`), `vcpus`, `memory_mb` (rounded as above) and `cpu_model`. `podium-judge size` prints the numbers for the settings in its own environment (the pre-start step runs it with `judge.env` loaded) and changes nothing.

**After a resize**: stop the VM, change the machine type, start it, read the start line, then run `podium-judge calibrate` with the judge stopped and compare with the table below. A resized E2 machine can come back on a different CPU model, which shows in `cpu_model` and in the timings. If the numbers are not close to the table, the time limits calibrated for production no longer apply to that machine; do not run a graded contest on it until you have looked.

Calibration of the production machine (Google Cloud `e2-standard-2`, 2 vCPU, 8 GB, Intel Xeon at 2.20 GHz, two lanes; measured with `podium-judge calibrate`, 2026-11-08):

| Language | Compile wall (ms) | Hello CPU (ms) | Hello whole step (ms) | Sort 1e6 CPU (ms) | Sort peak memory (MB) |
|---|---|---|---|---|---|
| C++17 | 134 | 2 | 25 | 245 | 5 |
| Java 21 | 736 | 52 | 71 | 697 | 43 |
| Python 3 | 49 | 31 | 55 | 1218 | 110 |
| JavaScript (Node 22) | none | 58 | 80 | 682 | 129 |

**Containers and small machines.** The sizing reads the machine's memory from `/proc/meminfo`, not a container's limit: in a container (Docker, a cgroup memory limit), set `PODIUM_JUDGE_MEMORY_BUDGET_MB` by hand, within the limit. A machine with less than 2 GB keeps today's 1,024 MB budget and 1,100 MB cap, which can exceed its memory, as before.

**Upgrading.** A `judge.env` with `PODIUM_JUDGE_LANES` above the machine's vCPUs (for example 2 on a 1 vCPU machine) used to start and is now refused at start, naming the variable and the vCPU count; lower it or empty it.

The 8 GB budget of 3,900 MB was in use during the 700 and 1,000 student load tests of 2026-11-14 on a 2 vCPU, 8 GB test VM. Sizes above 8 GB are not measured under load; their numbers come from the formula.

### Litestream (`/etc/podium/litestream.env`)

Read by the `podium-litestream` unit; template `deploy/litestream.env.example`. A start-up check (`/usr/local/lib/podium/check-litestream-env`) logs `set` or `missing` for each variable and refuses to start while any is empty or `change-me`. All are required.

| Variable | Purpose |
|---|---|
| `LITESTREAM_ACCESS_KEY_ID` | Key ID of an application key limited to the backup bucket, read and write. Backblaze B2: Application Keys, Add a New Application Key. Secret. |
| `LITESTREAM_SECRET_ACCESS_KEY` | That key's secret (B2 shows it once). Secret. |
| `PODIUM_BACKUP_BUCKET` | The bucket: private, encrypted, "keep only the last version". |
| `PODIUM_BACKUP_PATH` | Folder inside the bucket, for example `podium`, with no leading or trailing slash (the unit refuses to start otherwise). |
| `PODIUM_BACKUP_ENDPOINT` | The bucket's S3 endpoint with `https://`, for example `https://s3.us-west-004.backblazeb2.com` (B2 shows it on the bucket's page). |
| `PODIUM_BACKUP_REGION` | The region in that endpoint, for example `us-west-004`. |

Any S3-compatible store works the same way (Cloudflare R2, Wasabi, AWS S3): set its endpoint and region.

### Nightly backup (`/etc/podium/backup.env`)

Read by `podium-backup.service`; template `deploy/backup.env.example`. Every variable is optional. At start the script prints each one as `set`, `default` or `missing`, never a value, and stops with a message naming the variable and this file when one is wrong (a bad number of days, a heartbeat URL that is not `https://`).

| Variable | Default | Purpose |
|---|---|---|
| `PODIUM_DB_PATH` | `/var/lib/podium/db/podium.db` | the live database to copy |
| `PODIUM_TESTS_DIR` | `/var/lib/podium/tests` | the live test files and sources |
| `PODIUM_BACKUP_DIR` | `/var/backups/podium` | where each night's folder goes |
| `PODIUM_BACKUP_KEEP_DAYS` | `14` | nights kept |
| `PODIUM_SERVER_BIN` | `/usr/local/bin/podium-server` | the binary whose `check` verifies each backup |
| `PODIUM_HEARTBEAT_URL` | empty: no ping | an `https://` URL pinged after every fully successful run, for a dead-man check. Secret |
| `PODIUM_OFFSITE_BUCKET` | empty: no offsite copy | a second S3-compatible bucket, at another provider than Litestream's, that receives each checked night as `<stamp>.tar.gz` (database and test files, V3-30). Set it and the four below, or none |
| `PODIUM_OFFSITE_PATH` | `podium-nightly` | folder inside that bucket |
| `PODIUM_OFFSITE_ENDPOINT` | none | the bucket's `https://` S3 endpoint |
| `PODIUM_OFFSITE_REGION` | none | the bucket's region |
| `PODIUM_OFFSITE_ACCESS_KEY_ID`, `PODIUM_OFFSITE_SECRET_ACCESS_KEY` | none | a key that may read and write objects in that bucket and nothing else, no delete. Secret |

With the offsite bucket set, a night whose upload fails keeps its local folder, sends no heartbeat and fails the unit (so the failed-unit alert fires). A bucket named without its key, or a key without a bucket, is the same failure. Nothing offsite is deleted by the script: a lifecycle rule on the bucket ages archives out (see "Google Cloud"). Offsite archives are not client-side encrypted; their confidentiality rests on the bucket provider's server-side encryption and separate scoped keys (accepted risk). Run `podium-restore` as root so it can read the root-only bucket env files; the script drops privileges to `podium` before listing, unpacking, copying backup files or running `podium-server check`, and refuses offsite archives containing symlink or hardlink members.

### Alerts (`/etc/podium/alert.env`)

Read by `podium-alert@.service` and `podium-check.service`; template `deploy/alert.env.example`. `podium-check` also honours `PODIUM_ALERT_BIN` (the alert script to call, default `/usr/local/lib/podium/podium-alert`), an internal override for testing the checker on another machine; never set it on the VM.

| Variable | Default | Purpose |
|---|---|---|
| `PODIUM_ALERT_WEBHOOK` | empty: alerts fail | `https://` URL that takes a plain-text POST, for example `https://ntfy.sh/<long random topic>`. The topic name is the secret. Without it the alert unit fails, which `install.sh verify` reports |

### Judge cache

`PODIUM_JUDGE_CACHE_DIR` (owned by `judge`, mode 750) holds three directories. All of it can be deleted with the judge stopped; it refills on demand.

| Directory | Holds | Size |
|---|---|---|
| `blobs/` | tests, sources (including every submitted program) and custom inputs downloaded from the server, by SHA-256, re-hashed on download | at most `PODIUM_JUDGE_BLOB_CACHE_MB` (2 GB); when a job ends above it, the least recently used files go until it is under 90 % of the cap; files a running job holds are kept |
| `jobs/` | scratch files of running jobs (program outputs), removed when each job ends | small |
| `compiled/` | the compile cache: compiled programs and checkers, keyed by language, compile command and source | at most 500 MB, least recently used removed after every job; entries in use are kept |

### Judge token

The installer sets it (v1.3): when `sudo ./install.sh dirs` creates `server.env` and `judge.env`, it writes one random token (32 bytes as hex) into both, mode 600 and owned by root, and never prints it. A re-run keeps the token already in either file, so the judge keeps working.

To rotate it:

1. Generate a new one: `openssl rand -hex 32`.
2. Put the same value in `/etc/podium/server.env` and `/etc/podium/judge.env` as `PODIUM_JUDGE_TOKEN` (`sudoedit` each file).
3. `sudo systemctl restart podium-server podium-judge`.

Rotating means all three steps. A job the old worker held is handed out again once its lease runs out (60 s).

### Stopping the judge

`sudo systemctl stop podium-judge` is graceful: the worker stops claiming, every lane finishes and reports the job it holds, then it exits. Jobs take seconds; the unit waits up to 20 minutes (`TimeoutStopSec`) and signals only the worker, not the isolate runs it started (`KillMode=mixed`). A second stop signal, or the timeout, abandons the running jobs: the server hands each out again once its 60 s lease runs out, as after a crash. There is no global "pause judging" (pause is per contest), so stopping the judge is how an upgrade drains the queue's running work.

## Judge API listener

The judge worker talks to the server over a second HTTP listener, `PODIUM_JUDGE_LISTEN` (default `127.0.0.1:8081`), with a bearer token. The routes are in `docs/API.md`.

| Rule | Why |
|---|---|
| It is a separate listener, never behind Caddy | Caddy proxies only `PODIUM_LISTEN`, so the judge routes are not reachable from the internet even if a proxy rule is wrong. |
| It must be a loopback address | The token reports verdicts. Binding to loopback means nothing on the network can try it; the server refuses to start with any other address. |
| A judge on another machine uses a tunnel | Run the tunnel from the judge machine, then set `PODIUM_SERVER_URL` to its local end. |

A remote judge over SSH, run on the judge machine with an account on the VM that may only forward ports (keep it up with a systemd unit or `autossh`):

```sh
ssh -N -L 127.0.0.1:8081:127.0.0.1:8081 tunnel@contest.example.edu
# judge.env on that machine: PODIUM_SERVER_URL=http://127.0.0.1:8081
```

On the VM, limit that account's key to this one forward, so it can reach neither a shell nor the web listener on 8080 (where it could set `X-Forwarded-For` as if it were Caddy). In `~tunnel/.ssh/authorized_keys`:

```
restrict,port-forwarding,permitopen="127.0.0.1:8081" ssh-ed25519 AAAA... judge-machine
```

Over WireGuard, run the same forward to the server's WireGuard address; the listener itself stays on loopback. Never run judge workers on machines students can reach: the token is enough to report verdicts.

## Rate limits

Checked by the server before anything is queued. Every refusal is `429` with the wait in the message, in `retry_after_s` and in a `Retry-After` header.

| Limit | Value | Applies to |
|---|---|---|
| Pending submissions | one per user per problem (a queued rejudge does not count) | Submit |
| Heavy reads | 10 a second per user, bursts of 20 | the contest list and page, the contest workspace, the standings, the organisers' workspace, the integrity pages and the account lookup |
| Gap between submits | per user and problem: 5 s for organisers trying a problem; in a contest, its `min_gap_s` (default 30 s); with `unlimited_submissions` on, across all problems and at least 10 s | Submit |
| Submissions per problem | the contest's `max_per_problem` (default 15); none when `unlimited_submissions` is on; none for practice | Submit in a contest (`400`) |
| Pending runs | one per user, across problems | Run |
| Gap between runs | 2 s per user | Run |
| After a compile that ran out of time or memory | that user's Run and Submit in the same contest are refused for 60 s; kept in memory, so a restart forgets it. The judge does not cache that compile, so the same code compiles again after the 60 s. Rejudges do not count | Run, Submit |
| Draft saves | one per user every 2 s | drafts |
| Code | 64 KB, UTF-8 | Run, Submit, drafts |
| Custom input | 64 KB | Run |
| Request body | 160 KB | Run, Submit, drafts |
| Integrity events | one batch per user every 5 s, 100 per request; after 5,000 per user per problem, more are dropped | the editor's paste, blur, focus and full-screen exit events |
| Clarifications | 5 unanswered questions per student per contest (`400`) | Ask |
| AI requests | one running per admin; a wizard run at most 6 minutes, Edit with AI and Fix with AI at most 3 (`429 busy` with `Retry-After: 10`) | the AI wizard |
| Event streams | 4 per user (a fifth replaces the oldest, which is told and stops reconnecting), 5,000 in total (then `503`, and the page polls) | `GET /api/events` |
| Open requests | 8 at once per browser session, event streams aside (`429` with `Retry-After: 1`) | every API route with a session cookie |
| Time to send a request | headers within 10 s, the whole request within 15 s; 120 s for the routes that take an upload | every route; the long one for pack import and test replacement |
| Request body at the edge | 33 MB on pack import (`/api/admin/problems/import`) and test replacement (`/api/admin/problems/*/tests`), 5 MB on AI answer review (`/api/admin/ai/drafts`, `/api/admin/ai/answers/open`), and 1 MB on all other routes (Caddy refuses more with `413` before the server sees it) | everything through Caddy |
| Before sign-in | per client address: 2,500 at once refilled at 50 a second for `/healthz`, `GET /api/auth/config` and sign-out; 2,000 at once refilled at 20 a second for test sign-in. `/api/auth/google/start` has no per-IP bucket; the Google callback checks the sealed flow cookie and single-use state first and caps outbound exchanges to Google at 20 in flight globally (a refused Google step lands on `/signin?error=rate_limited`). IPv6 addresses share one budget per /64; requests from the VM itself are not counted | the routes before sign-in |
| Unknown session cookies | per client address, 1,000 at once refilled at 10 a second, counted before the database is read; a session the server issued or accepted in the last minute is never refused, so forged cookies from one campus address cannot lock out the students behind it | every route with a session cookie |
| Sign-in attempts | each attempt (its state cookie) finishes once; a replayed callback lands on `/signin?error=expired` without a call to Google | the Google callback |

A retried Submit with the same `client_key` returns the first submission and is not counted again, so a flaky network does not trip these limits. Only the contest limits are configurable, per contest in its settings.

## Running a contest

All of this is in the web app, on the contest's tabs Setup, Live and Results; the routes are in `docs/API.md`. Organisers, admins and owners run contests; students never see an organiser screen.

**Before.** In Setup, add validated problems (each is pinned to the version you validated; adding, removing and reordering save at once), or use "Add to contest" in the problem editor. Every field saves as it changes. Six inputs show (title, problems, start, length in minutes, hidden minutes at the end, languages); the rest, the four exam options among them, sits under Advanced. Then publish with "Publish contest" in the title row: it asks first and lists the checks beside the form (problems validated, the start ahead, a language). An unpublished contest reads "Draft" on every organiser screen. Publishing refuses a problem that changed since it was added. Who may take part is decided by the list of people in the Dashboard: anyone who can sign in can enter a published contest, unless "Who can take part" under Advanced is set to "Only invited students". Then pick students from the sign-in list (search, tick, "Invite N") or paste addresses one per line and press Check to see what matches before "Invite N"; only enabled students on the list can be invited, so add newcomers to the list first. Invites can be added at any time, including during the contest (the student gets the time that remains). They cannot be removed from the start until everyone's time is up; to stop a student mid-contest, an admin disables the account. Under Advanced, "Contact email for this contest" is shown on the contest page as "Questions about this contest? Email ..." under the Organisers line; leave it empty to show none. Organisers type it themselves: account emails are never shown to students, and an organiser with no name is left out of the Organisers line they see. Organisers listed on the contest manage it; other organisers see it read-only. The honour code students accept lists what is recorded and for how long, and, when exam options are on, which measures apply. Under Advanced, "Exam mode" turns the four exam options on together (they show ticked and read "Set by exam mode") and adds "Exits allowed" (0 to 20) and "When the limit is passed" ("End the attempt" or "Only record"). Exam mode and the limit are locked once the contest starts; the on-limit choice can change at any time. Students then read an exam rules list and press "Start the exam" instead of the honour button.

**During.** Live opens with one sentence on how it is going ("Live, 30 started, 1 question waiting, judge fine." or "Judge not seen for 3 minutes."; the second means no judge is working: check `podium-judge` on the VM), then Announce, Extend, Extra time, Pause judging, History of changes and If something goes wrong. Banners appear only when something needs action: an edited problem students have not got yet, tests that changed, a judge that is not taking work, judge errors. Questions sit beside the work from 1024 px and come first on phones. Every announcement asks before it reaches every student; after Pause, Resume, Extend and Judge again a suggested announcement waits in the box and is never posted by itself.

| Situation | Action | Effect |
|---|---|---|
| A typo or an unclear sentence in a statement | Edit the problem (a reason is required while the contest runs), then "Update students now" on Live, then post the offered announcement | Students keep the old statement until the update. No validation or rejudge is needed for a statement-only change. |
| A test or the checker is wrong | Pause judging, fix the problem (with a reason), validate it, "Update students now", Judge again for the problem, Resume | Pause holds the contest's submissions in the queue (nothing is lost; students can keep submitting). Until the contest is updated, run and submit on it answer "This problem is being updated by the organisers." Judge again re-runs every submission of the problem at priority 50 with the new tests, including those still waiting for the judge on the old tests; the board recomputes as results arrive (at most every 2 s). Pressing it twice adds nothing. |
| A problem was edited after the contest ended | "Update students now" on Live; read the second dialog first | On an ended contest, if the edit changes the problem's points, this changes the contest's final scores and every student's total. The dialog lists the problem and how many students are affected, and nothing changes until you confirm it a second time. The change is recorded as "Final scores changed by an update" in the history of changes. If no points change, it applies at once. |
| One submission looks wrongly judged | Judge again on its row | Only it is judged again. |
| The contest must stop now (a leak, a broken problem nobody can fix in time) | End now, in Live's title row | Asks first, then sets the end to the server's now: everyone's time ends at once, queued submissions are still judged, students see Ended (and practice opens when the contest has it). Students given extra time keep it; remove it first if it must end for them too. Ended before the hidden minutes, the board is not frozen; ended during them, the frozen moment stays where students saw it (rounded up to whole minutes, never to zero). Moving the end earlier in Setup does not do this. |
| Lost time for everyone (power cut, network) | Extend by N minutes | Everyone's end moves; open pages get the new end at once. Extensions add up. Refused once the contest has ended (`409 contest_ended`). |
| One student lost time (crashed laptop, accommodation) | Extra time for that student (0 removes it) | Only their end moves; give a reason for the record. |
| A question many students will have | Answer it for Everyone, or post an announcement | Arrives on every open page as a banner. |
| The judge is behind | Watch the opening sentence and the feed | Setter work (validation, generation) is limited to one lane while a contest is live; runs never take every lane from submissions. |

**After.** Students see the frozen board from the hidden minutes until everyone's time is up (including extra time), then the full board. To keep the result for a reveal, tick "Keep the hidden results hidden after the end until you reveal them" under Advanced before the end: students stay on the frozen board until you press Reveal on Results, which asks once. Results also offer Similar code (see "Integrity checks"), Download CSV (spreadsheet-safe: cells that would start a formula get a leading `'`; times in your browser's zone) and Download JSON. Practice opens only once every student's time is up. Duplicate, in Setup's More menu, runs a contest again with a new start.

**Retention.** Integrity evidence (paste, focus and full-screen events, second sessions, each submission's typed and pasted counts, full-screen exits and client hash) is deleted 180 days after a contest ended for everyone (D47). The server applies this a minute after start-up and every 12 hours and logs `integrity data past retention removed` with counts. Scores, submissions, code and integrity decisions are kept.

**Unused test files.** The same 12-hourly pass deletes files in `PODIUM_TESTS_DIR` that nothing refers to any more: tests replaced by new ones, old copies of reference solutions, checkers and generators, and runs' custom inputs. A file is kept while any problem's test, any submission or run, or any job that is waiting, running or less than 7 days old names it, and for a day after it was last saved; the judge's own uploads that were never used go after a day too. The log line is `unused test files removed` with counts and MB. Nightly backups keep their own hard-linked copies, so a file removed here is still in the backups taken before.

## Running a Safe Exam Browser contest

Safe Exam Browser (SEB) mode adds no new environment variable. Read this with docs/INTEGRITY.md. No step below needs a terminal: SEB on macOS closes Terminal when it starts.

**Before the exam**

1. If you want a custom master code instead of the generated 12-character code, set it on the contest Setup page before downloading the contest file (the first download or student file fetch freezes it).
2. Open the contest's Exam or Setup page, then choose **Organiser sheet** and print it. Only the organiser sheet shows the master code; it is a secret, so keep it at the room desk. Opening it is logged. Then press **I have the master code** on the pre-start checklist on the Exam page (logged in the audit log).
3. Download the contest file from the Setup page for any student whose `sebs://` link does nothing. Students do not get a download.
4. Check the **Needs attention** strip on the Exam page five minutes before the start.

**During the exam**

| What staff see | What to do |
|---|---|
| Needs attention: run password never signed in | Reveal the run password from the student row (shown for 60 s with a Hide button, logged), or switch the student to browser mode |
| Needs attention: 0 reconnects left | Press **Give one more reconnect** on the strip or student row (also in the row's **More** menu for any active student) |
| Status note: Safe Exam Browser settings do not match | Switch that student to browser mode with a reason, then they sit the exam in their normal browser |
| Student must leave SEB mid-exam | Type the master code into SEB's own quit icon with the student looking away. Never say it aloud |
| Flag: signed in again during the exam, "No signal since T" | Review it in the **Flags** table. A crash, a kill and a Wi-Fi drop look the same to the server |
| Most of the room is stuck | Open **Contest controls** and choose **Turn off SEB for everyone**, with a reason |

**One student's SEB crashed or was closed**

1. SEB shows a red screen about reopening a locked exam. It needs the master code.
2. Type the master code yourself with the student looking away. It shows as dots. Never say it aloud.
3. The student makes a new run password in their normal browser and signs in again. This uses one reconnect and their saved answers stay.
4. Give lost time back with a personal extension on the Live page.

**Server or Wi-Fi down (outage sheet)**

1. Read out the master code and have students type it in SEB's own quit box. Wait for SEB's error page first. On a Mac over Wi-Fi it can take a while.
2. Treat the master code as known from now on. Flags carry the load.
3. When the server is back, students make a new run password and open SEB again. A relaunch after an outage costs no reconnect, because the old session was last seen before the server started.
4. Give lost time back with personal extensions.

The master code can quit SEB or unlock a relaunch. Podium flags relaunches and does not prevent them.

## Integrity checks

The organisers' guide, what each signal means and the policy template are in `docs/INTEGRITY.md`. Owners and admins run checks and record decisions.

**Running a check.** Once the contest is over for everyone, extra time included, open Similar code from the contest's Results and press "Check integrity" (before that the page says "Check integrity after the contest ends for everyone."). The check runs on the server in the background, not on the judge (D49), so judging is unaffected; a few hundred students take well under a minute, and the page shows "Checking" until it finishes. One check runs at a time on the whole server; a second press anywhere answers `409 already_running`, "A check is already running. Try again in a minute." Running it again replaces the contest's signals, for example after a rejudge; decisions stay.

| What you see | Cause | What to do |
|---|---|---|
| "The check could not finish." | An error while reading submissions or tests | The server log has `integrity check failed` with the `run_id`, `contest_id` and the error. Fix the cause and run it again. |
| "The server restarted during the check." | The server stopped while a check ran; at start-up it marks such checks failed and logs a warning with the count | Run it again. |
| No signals on a short problem | Programs under 40 tokens are skipped, and code everyone shares does not count | Expected: short problems cannot tell copying from the one natural solution. |

**Deciding.** Read the signal and, for similar code, the side-by-side view; look at both students' timelines. Download the similar pairs as CSV for the college's own process. Then record one decision per student, No action, Warning or Exclude from this contest, with a reason of at least 10 characters; a new decision replaces the old one. Exclude takes the student off the board and out of the export at once.

The server logs `integrity check started` and `integrity decision` at info with ids only (`by`, `contest_id`, `user_id`, `run_id`, `decision`); reasons and code never go to the log.

**Retention of checks.** The 12-hour pass also deletes the integrity runs and signals of contests that ended for everyone more than 180 days ago, the same cutoff as the events; a run still `running` is left for the next pass. The server logs `integrity checks past retention removed` with counts. Decisions and their reasons stay.

## AI wizard keys

The AI wizard ("New problem with AI", `docs/AUTHORING.md`) uses the organiser's own key for Anthropic, OpenAI, Google Gemini, OpenRouter or Groq (D111, v2.1.0 stage K). There is no variable for any of them and nothing to configure on the VM (decision D50).

| Provider | Where to get a key | The server calls |
|---|---|---|
| Anthropic | Claude Console (console.anthropic.com), API keys; a workspace with a spending limit is a good idea | `api.anthropic.com` |
| OpenAI | OpenAI platform (platform.openai.com), API keys; a project with a budget | `api.openai.com` |
| Google Gemini | Google AI Studio (aistudio.google.com), Get API key | `generativelanguage.googleapis.com` |
| OpenRouter | openrouter.ai, Keys; free models end in `:free` | `openrouter.ai` |
| Groq | console.groq.com, API Keys | `api.groq.com` |

OpenRouter and Groq speak the Chat Completions shape. Their addresses are fixed in the server code, so they cannot be changed from the key form or from a setting, and no request can make the server call another host. **What the provider sees:** the problem text (a brief, pasted text, or the files of a problem being edited) is sent to the provider you choose. Free plans may keep what is sent. The key form says so under the key field for these two providers. The key itself stays in server memory for 2 hours, never in the database, a log, `cache/` or a backup, as for the three built-in providers.

Adding a key:

1. In podium, signed in as an owner or admin, open "New problem with AI" on Problems. With no key yet the key form sits on the wizard itself; later, "Change key or model" opens it. Choose the provider and paste the key.
2. The server checks it by listing the provider's models, which costs no tokens, and offers the models that can write a problem (each provider's filter is in `docs/API.md`, "AI wizard (admin)"). Choose one, or type a model id the list does not show yet; the server checks that id with the provider's model lookup, also free.
3. The form shows "Key active until 14:32". A refusal says why in one sentence ("OpenAI refused the key. Check it and paste it again.", "Google says this key has used up its Gemini quota. ..."), never repeating the key.

A session can hold one key per provider; the last one saved is the one the wizard uses. No model is preselected: model names change faster than releases, so the list comes from the provider each time. Anthropic requests to the models that offer it have server-side refusal fallbacks switched on (beta `server-side-fallback-2026-07-01`): when the safety classifier refuses a request for a reason that does not apply to a fallback model, that model answers instead, and the answer may come from a different model than the one chosen (D54). OpenAI requests are sent with `store: false`.

| Stored | Not stored |
|---|---|
| The drafts the wizard creates (origin `ai`), like any problem | The key: held in the server's memory only, tied to the session that pasted it |
| A log line per request with user id, provider, model and outcome code | The key, the brief, the pasted text or the model's answer in any log; the key in any job payload, the database, backups, `cache/` or the judge |

- The key lasts 2 hours, then the form asks for it again. Signing out, signing in again in the same browser, "Forget key" in the account menu, or restarting the server forgets it at once.
- Each admin's key is their own: another admin's session cannot use it.
- One AI request per admin at a time: a wizard run at most 6 minutes, Edit with AI and Fix with AI at most 3. The server log has one `ai wizard attempt` line per model call with `wizard_id`, `attempt` and `seconds`, never the answer.
- The server needs outbound HTTPS to the chosen provider's host (table above). If the VM's firewall blocks it, every request ends with "The provider is unavailable. Try again in a few minutes."
- The three provider clients use the standard library only. Nothing uses memory while idle.

Testing mode (`PODIUM_MODE=testing`, `make dev-test`) also offers a "Test provider (canned problems)": no key, no network, two canned problems whose programs really work on the judge (one about a maximum subarray when the brief or text mentions "subarray" or "stretch", a pair sums problem otherwise). Use it to try the whole pipeline (draft, inputs, outputs, validation). It does not exist in dev or production, and only builds with the tag `fakeai` have it (`make dev-test` builds that way; the release binary does not).

A wizard run for a function problem adds judge work: one job per language to check, 7 for four languages, at priority 88 (after input and output generation at 85, before validation at 90). Fix and Check on the problem page add 2 jobs and 1 job. They use the same judge lane and sandbox, and nothing needs configuring. While they run the problem is refused for Validate and for contest pins; see `docs/AUTHORING.md`, "Check a language".

## Custom wizard prompt

The wizard's system prompt has two parts. The security part (the brief or pasted text is data, rewrite never copy, answer with one JSON object in the schema) is fixed in code and always sent first. The authoring rules (statement sections, samples, subtasks, generator, validator, reference, brute force, checker, length) are built in, and `PODIUM_AI_PROMPT_FILE` can replace them without a rebuild.

1. Print the built-in rules to start from: `podium-server print-ai-prompt > /etc/podium/ai-rules.txt`.
2. Edit the file. At most 16 KB, UTF-8, not empty. Keep what the JSON schema needs: the rules describe the same fields as the schema, so renaming a field in the text confuses the model.
3. Set `PODIUM_AI_PROMPT_FILE=/etc/podium/ai-rules.txt` in `/etc/podium/server.env` and restart `podium-server`.
4. The start-up log says `ai prompt` with `default` or `file sha256:<12 hex>`; the text is never logged. Admins and owners see "This site uses a custom prompt" on the wizard page.
5. Try one wizard run after every change.

A missing, empty, oversized or non-UTF-8 file stops the server with a message naming the variable and the path; it never falls back to the default quietly. Rollback: remove the variable and restart. A change needs a restart; the file is read once.

## Prompt source precedence

Each AI prompt kind has an active text with one source, in this order:

| Kind | 1. Database | 2. File | 3. Built-in |
|---|---|---|---|
| Wizard rules | newest non-reset row of `ai_prompt_versions` | `PODIUM_AI_PROMPT_FILE` when set | the text `podium-server print-ai-prompt` prints |
| Pack rules (prompt for another AI) | newest non-reset row | none: there is no `PODIUM_PACK_PROMPT_FILE` | the text `podium-server print-pack-prompt` prints |
| Preferences | newest non-reset row | none | empty |

The owner edits the two rules kinds and an admin or the owner edits the preferences in the Dashboard, tab AI prompts. A reset row means "use the next source" and never brings back an older edit. A save needs no restart and takes effect on the next wizard run or pack prompt request; a run already started keeps the text it began with. The fixed security part of the wizard prompt and the generated format-and-limits part of the pack prompt are in code and cannot be edited. No new environment variable was added.

The start-up log has one `ai prompt source` line per kind: `source` (database, file or built-in), and the version id, who and when for a database row, or the file's sha256. The text is never logged. A save refuses a body that is empty, over 16 KB (rules) or 2,000 characters (preferences), not UTF-8, or that looks like a key, so a database text cannot stop the server from starting.

History lives in `ai_prompt_versions`, an insert-only table (triggers refuse update and delete), and is included in backups. Migration 0015 creates it; the previous binary refuses a database that records it, so rolling back means restoring the pre-upgrade backup. After a release changes the built-in text, the editor warns "The default changed since this version was saved" on a stored version that was saved against the old default.

## Behind Caddy

| Setting | Where | Why |
|---|---|---|
| Admin API off (`admin off`) | global options of the Caddyfile | nothing on the VM can reconfigure Caddy over `localhost:2019`. A change to `/etc/caddy/Caddyfile` needs `sudo systemctl restart caddy`; `systemctl reload caddy` fails by design |
| Server timeouts (`read_header 10s`, `read_body 2m`, `idle 2m`) | global `servers` block of the Caddyfile | bounds slow-header and slow-body clients on the 2 GB VM; no `write` timeout is set so `/api/events*` SSE streams stay open |
| Per-route `request_body` (`33MB`, `5MB`, `1MB`) | `handle` blocks in the site block | 33 MB only on pack import and test replacement, 5 MB on AI answer review routes, and 1 MB on all other routes; bigger bodies stop at the edge |
| `reverse_proxy 127.0.0.1:8080` | the site block | the server listens on loopback only (production refuses anything else) |
| `X-Forwarded-For` | set by Caddy | Caddy has no `trusted_proxies`, so it ignores any `X-Forwarded-For` a client sends and sets the header to the client's own address. The server uses the header's last address, and only when the connection comes from loopback; from any other peer it uses the peer address. Sessions, integrity hashes and logs use that address |

What the loopback rule relies on: only Caddy connects to `127.0.0.1:8080`. Sandboxed programs have no network, the firewall drops outside traffic, and a remote judge's tunnel key is limited to port 8081 (see "Judge API listener"). Do not run other services on the VM that forward traffic to 8080.

## Firewall and ssh

`install.sh firewall` leaves only ssh, 80 and 443 open. Check with `sudo ufw status verbose`. Then make ssh key-only, once your key works (keep a second session open while you try):

```sh
echo 'PasswordAuthentication no' | sudo tee /etc/ssh/sshd_config.d/90-podium.conf
sudo sshd -t && sudo systemctl restart ssh
```

Your provider's own firewall, if it has one, should allow the same three ports.

Some cloud images load their own iptables rules at boot. Oracle Cloud's Ubuntu images do, for example (netfilter-persistent): ssh, then a bare `REJECT` in INPUT and FORWARD, ahead of where ufw adds its rules, so 80 and 443 stay closed whatever ufw says. Installing ufw removes netfilter-persistent (ufw declares that it breaks it), so from the next boot only ufw's rules load; `install.sh firewall` also deletes the image's two `REJECT` rules from the running system, so the site answers without a reboot. `install.sh verify` fails when a `REJECT` sits ahead of http and https in `iptables -S INPUT`.

## Event stream behind Caddy

`GET /api/events` is a server-sent event stream that stays open as long as the page does. It needs no extra Caddy configuration: Caddy passes `text/event-stream` responses through without buffering, and the shipped Caddyfile also sets `flush_interval -1` and leaves `/api/events` out of compression. The server sends `event: clock` every 25 s, which keeps the connection from looking idle to any proxy in between.

Check it from the VM with a session cookie copied from the browser:

```sh
curl -N -H 'Cookie: __Host-podium_session=<value>' https://contest.example.edu/api/events
# event: clock
# data: {"server_now":1792183192400}
```

If clock lines arrive in bursts or only when the request ends, something between the browser and Caddy (a campus proxy or a CDN) is buffering; the page then falls back to polling every 15 s, which still works but costs more requests.

## Health

- `curl -fsS http://127.0.0.1:8080/healthz` returns `{"status":"ok","db":"ok"}`, or HTTP 503 when the database is unreachable.
- The judge API has no health route. `curl -s -o /dev/null -w '%{http_code}\n' -X POST http://127.0.0.1:8081/api/judge/claim` prints `401` when the listener is up (it asks for the token).
- Logs: `journalctl -u podium-server -u podium-judge -f`. They are JSON lines. The worker logs `job started` and `job finished` per job; the server logs `job leased` and `job closed`.
- `podium-server check` checks a database and its test files without changing them (see "Checking a database").
- `sudo /usr/local/lib/podium/podium-check status` prints the 15-minute health checks (free space, WAL, the judge queue, Litestream) without alerting; `sudo ./install.sh verify` checks the whole installation.

## Alerts

Nothing extra stays in memory: systemd starts a small unit when something fails, and a timer runs a check every 15 minutes (D70). Alerts go to `PODIUM_ALERT_WEBHOOK` in `/etc/podium/alert.env`; ntfy is the chosen channel. When the variable is absent from the environment, `podium-alert` reads it from that file itself, including alerts raised by a manual `podium-check` run.

| Signal | How | Repeats |
|---|---|---|
| A unit failed | `OnFailure=podium-alert@%n.service` on `podium-server`, `podium-judge`, `podium-litestream`, `podium-backup` and `podium-check`. A crash, an OOM kill, a failed backup or a stop that timed out posts "podium-judge.service failed on <host>" with where to look. The unit still restarts | at most one per unit every 10 minutes; the next says how many were held back |
| Free space | below 2 x the database (with its WAL) plus 2 GB on the database's filesystem | every 6 hours while it lasts, then "resolved" |
| WAL size | `podium.db-wal` above 256 MB | as above |
| Judge stalled | jobs waiting more than 5 minutes while no judge has asked for work for 2 minutes, read from the server's `/healthz` on loopback (`jobs_queued`, `oldest_queued_s`, `judge_last_claim_s`). The judge itself stops after 5 refused tokens in a row (exit status 4, not restarted, so the unit failed alert fires too): `PODIUM_JUDGE_TOKEN` must be the same in `server.env` and `judge.env` | as above |
| Litestream | the unit is not running, the bucket cannot be listed, or the database changed more than 10 minutes after the bucket's newest upload | as above |
| Backup missed | the nightly backup pings `PODIUM_HEARTBEAT_URL` after a fully good run; the heartbeat service alerts on silence | the service's own rule |
| Site down | an external uptime check on `https://<host>/healthz` every 5 minutes, from a free hosted checker in your own account | the checker's own rule |

Set up and prove it once:

1. Pick a long random ntfy topic (`openssl rand -hex 16`), subscribe to it in the ntfy app on your phone, and put `PODIUM_ALERT_WEBHOOK=https://ntfy.sh/<topic>` in `/etc/podium/alert.env` (`sudoedit`).
2. `sudo /usr/local/lib/podium/podium-alert test`: the phone shows "podium: test alert".
3. Fire each alert on purpose (the drill list is in `docs/RUNBOOK.md`, "Proving the safety net"): kill a unit with `sudo systemctl kill -s KILL podium-judge`, run the restore proof against a damaged copy with `sudo /usr/local/lib/podium/podium-check restore-proof --corrupt`, stop Litestream, fill a scratch file until the disk rule trips.

`podium-check restore-proof` restores the bucket's newest database into a scratch folder with `litestream restore` and runs `podium-server check -hash` on it against the live test files. Run it by hand once a term and write down how long it took (V3-10); `--corrupt` overwrites the scratch copy's schema page before the check, so it must alert.

## CPU profile and CPU sample line

Two tools answer where the server's CPU goes. Neither is an HTTP endpoint.

**CPU sample line (always on).** Every 10 s the server writes one line to `journalctl -u podium-server` with the message `cpu sample`. It says how the VM's CPUs were split between the web server, the judge and the sandboxes since the last line, and the memory peak of each. It is read from the control group files systemd keeps, and from nothing else: `cpu.stat` and `memory.peak` of `system.slice/podium-server.service`, `system.slice/podium-judge.service` and `isolate.slice` (every sandbox box), and the first line of `/proc/stat` for CPU steal. Where `memory.peak` is missing (kernels before 6.5), that tick uses the largest `memory.current` seen while it was missing.

| Field | Meaning |
|---|---|
| `interval_s` | seconds since the previous line |
| `server_cpu_pct`, `judge_cpu_pct`, `sandbox_cpu_pct` | CPU used by that group in the interval, as a percent of one CPU: 100 is one full CPU, so the two-vCPU VM tops out at 200 in all |
| `server_mem_peak_mb`, `judge_mem_peak_mb`, `sandbox_mem_peak_mb` | the group's memory peak in MB (since the group started, not per interval) |
| `steal_pct` | share of all CPU time the hypervisor took from this VM in the interval |

A value of `-1` means that reading was not available this time: the group does not exist yet (`isolate.slice` appears with the first sandbox box), its file could not be read, or its counter went backwards (the server or judge restarted); the next line measures again. The first reading after start-up only sets the starting point, so the first line comes 10 s after the server starts. Where the files do not exist (a laptop, Windows, a container) the server logs once `cpu sampling is off` and does nothing more. The sampler reads seven small files per tick and allocates a few KB; it stops at shutdown.

**CPU profile (testing mode only).** Set `PODIUM_CPU_PROFILE=/path/run.pprof` in a testing-mode run and the server records a CPU profile from start until shutdown, then closes the file. Read it with `go tool pprof -top podium-server run.pprof`. A run in dev or production mode with the variable set refuses to start and names it; the server never serves profiles over HTTP. Use it on the test VM during a load test; if standings encoding is in the top ten, set `PODIUM_STANDINGS_ENCODE_ONCE=on` and measure again.

## Judge timing line

For every submission and every Run the judge writes one line to `journalctl -u podium-judge` when the job ends, with the message `job timing`. It changes nothing about how a job is judged; it says where the time went. The fields, all times in milliseconds:

| Field | Meaning |
|---|---|
| `job_id`, `kind`, `language`, `lane` | the job, `submit` or `run`, the language id, and the lane's box number |
| `subject_id` | the id of the submission or run the job judges (the `id` of `GET /api/submissions/{id}` or `GET /api/runs/{id}`); the replay comparison joins its verdicts to this line with it |
| `total_ms` | from the claim to the end of the final report |
| `compiles`, `compiles_cached` | compiles this job needed (the program, and a custom checker) and how many came from the compile cache |
| `compile_wall_ms` | wall time of the compiles that ran; a cache hit adds nothing |
| `lock_wait_ms` | time spent waiting for the lock that lets one g++, javac or java run at a time |
| `setup_ms`, `cleanup_ms` | box set-up and clean-up, summed over every compile and test of the job |
| `tests`, `tests_wall_ms` | tests the student's program ran, and their summed wall time |
| `slowest_cpu_ms`, `slowest_wall_ms`, `slowest_limit_ms` | the test with the most CPU time: its CPU, its wall time, and the problem's time limit before the language factor |
| `checker_runs`, `checker_wall_ms` | custom checker runs and their wall time |
| `report_ms` | time spent sending reports and heartbeats to the server |

Not on the line, because the judge does not know them: how long the job queued, and its verdict. Validation and generation jobs write no timing line.

## Replay corpus and speed comparison

Three changes of v2.1.0 were decided by measurement: batched reports (`PODIUM_JUDGE_ASYNC_REPORTS`, J6), the precompiled header (`PODIUM_JUDGE_PCH`, J5) and the queue order at a contest's end (`PODIUM_QUEUE_END_ORDER`, J0). A test VM session decides each one by running the same work twice and comparing. Nothing here runs in production.

Result of the sessions of 2026-11-14 on a 2 vCPU, 8 GB test VM (three runs a side, 204 requests a run): the header ships on (heavy C++ compile wall 2,797 ms to 829 ms); batched reports stay off (report time was 0.6 percent of a job's wall time, the rule needs 10); the end order stays on (graded work drained in 69 s with it, 90 s without). A lower CPU share for the judge (CPU weight 20) was also tried and is not applied: it did not slow compiles, but in a 700 student k6 run it made the slowest 1 percent of requests much slower (3.6 s against 0.5 s).

The k6 contest load test on the same VM type (2 vCPUs, 8 GB), one run each, with the four example packs and k6 v2.3.0:

| Students | Release | p50 | p95 | p99 | Queue empty |
|---|---|---|---|---|---|
| 700 | v2.0.2 | 43 ms | 534 ms | 6,117 ms | 810 s after the close |
| 700 | v2.1.0 | 46 ms | 276 ms | 477 ms | 358 s |
| 1,000 | v2.0.2 | 1,950 ms | 4,612 ms | 6,024 ms | 1,296 s |
| 1,000 | v2.1.0 | 1,284 ms | 3,192 ms | 4,515 ms | 670 s |

No request failed in any run. One machine of this size is comfortable to about 700 students; for 1,000, resize for the day.

**The corpus** (`tools/loadtest/corpus/corpus.json`, with the programs beside it and in `problems/`): 17 programs, 30 Runs and 21 submissions per round (59 percent Runs; in a WSL2 run 302 of 520 jobs queued at the peak were Runs). It holds C++ that includes `<bits/stdc++.h>`, C++ without it, wrong answers, a compile error, a run error, two brute-force time-outs, Node, Java, and four programs that spin for a set share of their time limit. Each program has the verdict it must get as a Run and as a submission. **Replay** (`loadreplay`, built from `server/tools/loadreplay`) sends rounds of it in a fixed order at fixed moments, three times as densely in the last `-burst` minutes, with a unique comment on each source so every request compiles, waits for every verdict and exits 1 if any differs from the recorded one. It needs no k6. Setup and flags are in `tools/loadtest/README.md`.

**The comparison** (`loadcompare`, from `server/tools/loadcompare`) reads the runs of two arms: `verdicts.jsonl` from the replay and the judge's log (the `job timing` lines, joined to requests by `kind` and `subject_id`), with an optional `sampler.log` (`slice_oom_kills`). The A/A pair, two runs with nothing changed, measures the noise, and the script uses it. The thresholds are constants at the top of `server/tools/loadcompare/compare.go`, written before J5 and J6 existed:

| Change | Ships if |
|---|---|
| J5 | median compile wall of the heavy C++ jobs that really compiled drops at least 30 percent and by more than twice the A/A noise |
| J6 | report time is at least 10 percent of a job's wall time in the rush, read on the arm with J6 off, and the jobs of the arm with it on are no slower (within the A/A noise, at least 5 percent) |
| J0 | the drain of graded submissions is no slower and the p95 time to a verdict for graded submissions is not worse (the same allowance) |
| J1, after a resize | the same set of time-limit verdicts, the p95 CPU time of each program within its A/A noise (at least 10 percent plus 20 ms), no sandbox out-of-memory kill in the sampler |
| every arm | no verdict of any corpus program moved, no program missing |

```sh
loadcompare -change j5 -aa aa1,aa2 -base off1,off2,off3 -test on1,on2,on3
```

It prints PASS, FAIL or SKIP per check and `RESULT J5: ships` or `does not ship`; the exit status is 1 when it does not ship. The numbers of the 2026-11-14 session are the ones above.

## Metrics

`GET /api/admin/metrics` (organisers and above) answers what to watch during a contest, from two indexed queries and in-memory counters, so polling it every few seconds costs nothing noticeable. The route is in `docs/API.md`.

| Field | Meaning |
|---|---|
| `queue.queued`, `queue.leased` | jobs waiting and jobs a worker holds, all kinds; `queue.kinds.<kind>` splits them (`submit`, `run`, `validate`, `generate`, `generate_inputs`) |
| `queue.queued_paused` | waiting jobs held back because their contest is paused |
| `queue.oldest_queued_s` | age of the oldest waiting job |
| `queue.kinds.<kind>.finished_last_minute` | jobs closed in the last minute: the judge's current throughput |
| `queue.submit_wait_p95_ms`, `queue.submit_total_p95_ms` | for submissions judged in the last 10 minutes: 95th percentile from Submit to the judge picking it up, and to the verdict |
| `queue.failed_last_5_min` | jobs that failed (a judge error, three lost leases, a deadline) |
| `queue.leased_jobs` | each held job: id, kind, worker, attempts, seconds since its first claim |
| `events.connections`, `events.users` | open event streams, and people with at least one |
| `db.in_use`, `db.waits`, `db.wait_ms` | SQLite connections busy now, and how often and how long requests have waited for one since the start |
| `process.heap_mb`, `process.sys_mb`, `process.goroutines` | the server's memory and goroutines |

The throughput, latency and failure figures are kept in memory and start again from zero when the server restarts.

From the VM, with a session cookie copied from a signed-in organiser's browser (developer tools, Application, Cookies, `__Host-podium_session`):

```sh
C='paste-the-cookie-value'
watch -n 10 "curl -s -H 'Cookie: __Host-podium_session=$C' http://127.0.0.1:8080/api/admin/metrics | jq -c '{queued: .queue.queued, leased: .queue.leased, per_min: ([.queue.kinds[].finished_last_minute] | add), wait_p95_s: (.queue.submit_wait_p95_ms / 1000), streams: .events.connections, heap_mb: .process.heap_mb}'"
```

With an `http` base URL (testing mode, local development) the cookie is named `podium_session` instead. The cookie is a full sign-in: do not leave it in shell history on a shared machine, and sign out in the browser afterwards to end it.

## Retention

How long the server keeps each kind of data. The periods are constants in `server/internal/retention/periods.go`; `GET /api/auth/config` returns them as `retention`, and the privacy page renders its table from that response. A test fails when this table and the code differ, so change both together.

| Id | Data | Kept | How it ends |
|---|---|---|---|
| `sessions` | Sign-in sessions | 12 hours after sign-in | hourly sweep (while any role is kept signed in, the privacy page adds the idle period of a kept session) |
| `integrity_events` | Paste, focus, side panel and Safe Exam Browser records and flags during contests, their counts and similar-code checks | 180 days after the contest | retention pass every 12 hours (SEB run passwords clear on use; SEB codes clear when the contest ends) |
| `run_payloads` | Custom input and program output of a Run | 30 days | retention pass every 12 hours; the run's verdict row stays |
| `backups` | Backups | 14 days | `podium-backup` (`PODIUM_BACKUP_KEEP_DAYS`) and the bucket's lifecycle rule |

Everything else (submissions, scores, code, problems and their versions, audit logs, integrity decisions with their reasons) is kept until an owner erases a person with `forget-user` or deletes the database. v1.2 has no multi-year deletion; add one when a college policy asks for it.

The retention pass starts a minute after the server and then runs every 12 hours, in batches of 2,000 rows per transaction, and logs one line (`data past retention removed`). A run job's payload (the code and custom input it named) becomes `{}` and its output excerpts are emptied; the next blob collection then removes the custom input files. A run older than 30 days shows its verdicts and no output.

## Problem versions and disk use

Every new version of a problem stores the text of its programs in the test file store (`PODIUM_TESTS_DIR`), named by hash like the test files. The blob collector (the 24 hour grace period is unchanged) keeps the program and test files of three groups of versions: each problem's newest `GCKeepRevisions` (3, in `server/internal/problems/bringback.go`) versions, every version a contest pins or a submission was judged against, and nothing of a deleted problem. The files of older versions go like any unused blob. Archived problems keep theirs, so Restore and "Bring back this version" still work.

Versions made before v2.1.0 stored no program text. Their program files exist only while a judging job or another version names them, and their subtasks have no generator arguments, so they are never offered for bringing back. The test files of a problem's last three versions that the old collector had already removed are gone for good.

The extra disk is the size of the program and test files that only the kept versions refer to. Count it before the first deploy, on the production database, with read-only queries (nothing is copied off the machine):

```sh
sqlite3 -readonly /var/lib/podium/podium.db "
WITH ranked AS (SELECT id, problem_id, rev, row_number() OVER (PARTITION BY problem_id ORDER BY rev DESC) AS n FROM problem_revisions
                WHERE problem_id IN (SELECT id FROM problems WHERE deleted = 0)),
     kept AS (SELECT id FROM ranked WHERE n <= 3
              UNION SELECT revision_id FROM contest_problems WHERE revision_id IS NOT NULL
              UNION SELECT revision_id FROM submissions WHERE revision_id IS NOT NULL),
     files AS (SELECT input_sha AS sha FROM revision_tests WHERE revision_id IN kept
               UNION SELECT output_sha FROM revision_tests WHERE output_sha IS NOT NULL AND revision_id IN kept),
     now_files AS (SELECT input_sha AS sha FROM testcases UNION SELECT output_sha FROM testcases WHERE output_sha IS NOT NULL)
SELECT count(*) AS extra_files, coalesce(sum(b.size), 0) / 1048576.0 AS extra_mb
FROM files f JOIN blobs b ON b.sha = f.sha WHERE f.sha NOT IN (SELECT sha FROM now_files);"
```

The result counts only test files that the working copies no longer use and that exist today; the program files are a few kilobytes each (at most five per version, 64 KB each). If `extra_mb` is above 200, set `GCKeepRevisions` to 2 and rebuild. Measure it: a number is not a reason, the query is. The same total is `du -sh` of `PODIUM_TESTS_DIR` before and after the first collection that runs on the new build.

## Battles

Battles are off after an upgrade. An owner turns them on with `PUT /api/admin/battles/settings` (`{"on":true}`); no restart is needed. The settings live in the `settings` table:

| Key | Default | Meaning |
|---|---|---|
| `battles_on` | off | While off, every student battle route answers 404 and the site looks as if battles do not exist. Admin routes still work |
| `battles_players_max` | 15 | Most players in a room, 2 to 15 (a stored value outside that is read as 15) |
| `battles_during_contest` | on | Whether a room can be created while a contest is running |
| `battles_leaderboard_shown` | off | Whether students can open the battle leaderboard (its admin route comes with the leaderboard) |

### The Ratings tab

Admins and owners run battles and contest points from the Ratings tab of the Dashboard (`/admin/dashboard?tab=ratings`). The tab is loaded the first time it is opened, so it adds nothing to the first load. Admins see everything except the controls marked owner below; the server refuses those for an admin as well.

| To do this | Who | Steps |
|---|---|---|
| Turn battles on or off | owner | Ratings, "Battle settings", tick "Battles are on", Save battle settings. No restart is needed |
| Set players per room or allow battles during a contest | owner | Same form: "Players per room" (2 to 15), "Allow battles while a contest is running", Save battle settings |
| Turn contest points on or off | owner | Ratings, "Contest points", tick "Contest points are on", Save points setting. Off keeps every stored award and stops the sweep |
| Show or hide a leaderboard to students | admin, owner | Tick or clear "Show the battle leaderboard to students" or "Show the points leaderboard to students". It takes effect at once. The points box shows while points are on |
| Ban someone from battles | admin, owner | Use the Dashboard's Bans tab (`/admin/dashboard?tab=bans`) with scope `battles` (or `site`) and a reason. They leave waiting rooms at once and cannot create, join or play in a room; a battle already running continues. Lift the ban on the Bans tab to reverse it |
| Reset a battle name | admin, owner | Students, Reset name, confirm. The name goes back to the default and the student can choose another |
| Edit a rating | owner | Students, Edit rating, enter the new rating (-5000 to 5000) and the reason, Edit rating. The next battle starts from it. The reason stays with the adjustment; the site audit row "Battle rating edited" carries the old and new values |
| Set a student's contest points | owner | Students, Set points, enter the new total (0 or more) and the reason, Set points. The student's history shows "Adjusted by staff"; the site audit row "Contest points adjusted" carries the old and new totals |
| End a running battle | admin, owner | Battles, End battle, confirm. It is not rated. It works while battles are off |
| Read a finished battle | admin, owner | Battles, View. Real names are shown with the battle name beside them |

Staff always see a student's real name; the battle name is shown beside it, never alone. While points are off the points columns read Off and Set points is hidden. The edits are also listed in the Audit tab.

### Battle jobs and the code purge

Battle Submits and Runs are jobs in the same queue as contest work, at priority 60, so contest Submits, Runs and rejudges are claimed first. In `GET /api/admin/metrics` and `GET /api/admin/live` they are counted under their handler names, `battle_submit` and `battle_run`, in the per-kind queue figures; they never count as `submit` or `run` work, so the judging latency figures stay contest-only. The queue totals (`queued`, `leased`, oldest waiting) include them. A stuck battle job fails like any other job (deadline or three lost leases) and its player sees `judge_error`.

The battle sweep runs every 10 seconds. Once a day it empties the submitted source and drafts of rooms that ended more than 30 days ago, and the payloads and output excerpts of their battle jobs, 500 rows at a time. Verdicts, rooms and ratings stay. Nothing needs doing by hand; the figures are not part of the retention table above because the battle sweep, not the retention job, does the work.

Each change writes a site audit row. Admins and owners keep a student out of battles with a `battles` ban (or a site ban), which stops them creating, joining or playing in rooms until it is lifted or ends; blocks made before v2.2.5 were copied into battles bans. Admins and owners can also reset a battle name to its default (`POST /api/admin/battles/names/{user}/reset`). Routes and shapes are in `docs/API.md`. The list of blocked name words is in `server/internal/battles/blocked_words.go` (48 whole words, approved 2026-11-26); changing it needs a new build. A name chosen before a word was added stays until the student changes it or an admin resets it.

## Bans

Staff manage bans from the Dashboard's Bans tab (`/admin/dashboard?tab=bans`) or, for a single contest, from that contest's Console. Every ban requires an existing account, a reason (10 to 500 characters) and an optional end date, and writes an audit row (`ban_made` and `ban_lifted` in the site audit, plus `ban` and `ban_lifted` in the contest audit for `contest` bans).

| Scope | What it stops | Who can make and lift it |
|---|---|---|
| `site` | All API routes and event streams (refused in session auth); also removes the person from battle waiting rooms | admin (students only), owner (any account except another owner without demotion) |
| `contests` | Opening, running, submitting or practicing in any contest | admin (students only), owner |
| `contest` | Opening, running, submitting or practicing in that one contest (returns the ban screen in place of the statement and workspace) | organiser of that contest (students only), admin (students only), owner |
| `battles` | Creating, joining or playing in battle rooms; removes the person from waiting rooms inside the same transaction (running rooms finish) | admin (students only), owner |

Students never see the staff reason, only the ban scope and end time when set. Existing `battle_blocks` rows from v2.2.0 are copied into `battles` bans by migration `0022_v225_bans` (blank reasons are filled with "Copied from the battles block list").

## Site settings

The organisation details the sign-in page, the footer and the privacy page show: name, site contact email, phone and privacy contact. The footer reads "Problems with the site? Email ..." and sign-in "Cannot sign in? Email ..."; each contest can show its own contact on its page (contest setup above). An owner enters them on the Organisation tab of the Dashboard (`PUT /api/admin/site-settings`); they are stored in the database's `settings` table, not in an environment variable, and every change writes a `settings_changed` row to the site audit. Until they are entered the pages show nothing for them: the footer and the sign-in page fall back to `PODIUM_OWNER_EMAIL` as the contact address. Enter a role address (for example `podium@college.edu`) as the contact email so the owner's own address stops appearing on the sign-in page. That address is how people reach whoever runs the site: v1.2 has no contact form (V3-4).

What a visitor can read without signing in is listed in `docs/API.md` (`GET /api/auth/config`): the contact address, run mode, these settings and the retention periods. Nothing about contests.

## Exporting personal data

A person can ask whoever runs the site for a copy of the personal data Podium holds about them. By default only an owner can make an export; an owner can also allow admins on the Dashboard's Organisation tab ("Who can export personal data", stored in `settings` as `export_roles` and recorded under `settings_changed`).

Before you export:

1. Check the person's identity first. Do not send personal data to an unverified address or in reply to an unverified message.
2. Open the Dashboard's People tab, choose **Export data** on that person's row, pick the sections to include and the format (JSON, or a zip of CSV files plus their submitted code), and enter a reason (10 to 500 characters).
3. Send the downloaded file by a channel the person controls.
4. Delete your local copy of the file once they have it.

The export reads from a read-only database transaction and leaves out hidden tests, staff reasons (for bans, extensions, rating or points adjustments, and integrity decisions), session tokens, browser hashes, and any other person's details (other battle players appear only as a count). Only one export runs at a time (`409 export_busy`), and each file is capped at 50 MB (`413 export_too_large`; export fewer sections at a time if a large account exceeds the cap). Every completed export writes a `personal_data_exported` row to the site audit with the subject's email, chosen sections, format, reason and byte size; a refused or failed export writes no audit row.

## Erasing a person

A request to delete someone's data (a student who left, a privacy request to the contact address) is handled on the VM with `podium-server forget-user`. It is a dry run unless `-apply` is given:

```sh
sudo -u podium podium-server forget-user -db /var/lib/podium/db/podium.db -owner owner@college.edu asha@college.edu
# read the counts, then:
sudo -u podium podium-server forget-user -db /var/lib/podium/db/podium.db -owner owner@college.edu -apply asha@college.edu
```

It deletes the account's sessions, drafts, battle names, battle drafts, integrity events, exam exits and exam signals, clears the browser hashes on its submissions and the reasons given for its extra time (an accommodation can be health data), replaces its clarification questions with a removal note (the answers stay), replaces the name and email with `Removed user N` and `removed-user-N@removed.invalid` (N is the account id), clears the Google link and disables the account. Submissions and scores stay, so past standings stay correct under the placeholder. The site audit gets one `user_forgotten` row as the owner account (`-owner`, default `PODIUM_OWNER_EMAIL`), naming the account by id only, with the counts. Refused: `PODIUM_OWNER_EMAIL` itself, another owner unless `-allow-owner` is given (better: remove the role in the Dashboard first), an account already forgotten, an address with no account, and any run without the configured owner's address: `sudo -u podium` does not load `/etc/podium/server.env`, so pass `-owner` with the `PODIUM_OWNER_EMAIL` value.

Not touched, by design, and listed by the command: submissions, scores and code (under the placeholder); integrity decisions about them and their reasons; audit rows written before the erasure, which keep the address and text they recorded; and backups until they age out (14 days). If the person signs in again with the same Google account, a new, empty account is made.

## Checking a database

```sh
sudo -u podium podium-server check -db /var/lib/podium/db/podium.db -tests /var/lib/podium/tests
```

It opens the database read-only and prints: SQLite's `integrity_check` and `foreign_key_check`, the migrations recorded against those this binary knows (a database written by a newer server is reported, not touched), row counts, and whether every test file and program source recorded in the database is on disk with the recorded size. `-hash` re-reads every file and compares its SHA-256 with its name. It also checks that every problem's working copy is recorded by its newest revision and every contest pin names a revision (`revisions: ok`); anything else means a write skipped its revision and is a bug to report. Exit status 0 means sound, 1 means something is damaged or missing (listed), 2 means the check could not run. The nightly backup and `podium-restore` run it on every copy they make. A database from before v1.2 makes the server stop with "this database predates v3" (v3 is the old name of v1.2): move it away or restore a v1.2 backup.

## Rehearsing a migration on a copy

`podium-server migrate -db COPY -tests BACKUP/tests` applies the migrations of this binary to a copy of the database and runs `check` on it (exit codes as for `check`). It refuses the live database (the `PODIUM_DB_PATH` one or `/var/lib/podium/db/podium.db`) and any database with a `-wal` file beside it, which another process may have open. Use it before every schema-changing deploy (D68), with the new release's binary on a copy of the newest nightly backup. Always point `-tests` at the backup's own `tests/` folder: the live server removes unused test files every 12 hours, while the backup keeps its copy. Otherwise the rehearsal can report files missing from the live folder even though they exist in the backup. Without `-tests`, the command uses `PODIUM_TESTS_DIR`, else `/var/lib/podium/tests` when that folder exists (so `sudo -u podium` works on the VM without the server's environment), else `data/tests`. `check` uses the same default.

## Runs with a custom input

`podium-server runs-report` prints, per contest, how many runs students made and how many used a custom input, as a Markdown table. It reads the run jobs' payloads, which the retention pass empties after 30 days: run it within 30 days of the contest.

```sh
sudo -u podium podium-server runs-report -db /var/lib/podium/db/podium.db
```

## Validation troubleshooting

| What you see | Cause | What to do |
|---|---|---|
| "Waiting for the judge" and it never changes | No worker is claiming jobs: the judge is stopped, its token differs from the server's, or `PODIUM_SERVER_URL` is wrong | `systemctl status podium-judge`. In its log, `claim failed ... server answered 401` means the tokens differ; a connection error means the URL or the listener is wrong. Fix `judge.env` and restart the judge. Locally, `make dev` does not start a judge; use `make dev-test`. |
| The judge log says an isolate box could not initialise | The worker left the job leased and exited so systemd can restart it; the privileged pre-start helper clears only the boxes assigned to that judge | Check `systemctl status podium-judge` and `journalctl -u podium-judge`. The lease expires and the server requeues the job. `podium-check` still alerts if the judge remains unavailable. |
| "Validation could not finish: The judge stopped responding three times" | The worker held the job but stopped reporting three times (crash, restart, network) | Read the judge's log around that time, fix the cause, then choose Validate again. |
| "The judge took too long on this job and it was stopped" | The job passed its deadline: 4 minutes plus, per test, 3 minutes and six times the time limit, at most 2 hours, counted from the first claim | Usually a test far larger than intended, or a brute force or validator that is very slow. Check the limits and test sizes, then validate again. |
| "The judge could not run this validation: ..." | isolate failed, or a file could not be fetched | Run `sudo -u judge podium-judge calibrate` (with the worker stopped) to check isolate. |
| "The checker does not compile" with `testlib.h: No such file or directory` | The `testlib` install step has not run on this host | `sudo ./install.sh testlib`. On WSL2: `deploy/install.sh testlib` as root. |
| A custom checker takes several seconds to compile | Expected: `testlib.h` is a large header. Checkers get a 30 s CPU compile budget instead of the usual 10 s | Nothing. A checker that needs more than 30 s is reported as a compile error. |
| A second pack import waits | Imports, test replacements and pack downloads run one at a time, because each can hold over 100 MB in memory | Wait for the first to finish. |
| The editor's status stays on making outputs | No worker is claiming jobs, as for validation | As the first row. Output jobs run after contest work, before validation. |
| Generate inputs ends with "The generator failed on test 7 (subtask 2, seed 3)" | The generator crashed, ran out of time or memory, or printed nothing for that seed and those arguments | Run the generator locally with the same argv (`python3 generator.py 3 n=1000`), fix it, save, and Generate inputs again. Nothing was applied, so no test changed. |
| Run or Submit says "This problem cannot be judged yet" | Tests outside subtasks, or tests without an expected output | Fix the listed items in the editor; Validate makes missing outputs first. |

## When to deploy

A deploy restarts the server. Do not deploy in the 48 hours before a published contest, while one runs, or while its submissions are still being judged; `docs/RUNBOOK.md` has the rule. Nothing enforces it: v1.2 removed the guard that did, and its override, because each served a case no single-college contest has met yet (V3-4).

## Upgrade

The first release, `v2.0.0` with the codename Billota (V4-27; it carries v1.2 and v1.3), installs on a fresh VM (V3-12): nothing earlier was ever installed, and a database from before v1.2 is refused at start-up. Upgrades apply from the release after it.

```sh
sha256sum -c podium-<new>.tar.gz.sha256      # the checksum beside the tarball, from the GitHub release
tar xzf podium-<new>.tar.gz && cd podium-<new>
cat MANIFEST                                 # version, commit, arch, schema, migrations, protocol, upgrades_from
sudo ./install.sh upgrade
```

**What a release is.** `make release` (and the release workflow, on a pushed `v*` tag) puts two files in the tarball: `MANIFEST`, one `key=value` per line (`release`, `version`, `commit`, `built`, `arch`, `schema`, `migrations`, `protocol`, `upgrades_from`), and `SHA256SUMS`, the checksum of every other file. `podium-server -version` and `podium-judge -version` print the same version, commit, build date, schema and protocol, so you can match a binary to its release; `curl -s 127.0.0.1:8080/healthz` on the VM shows the running version and schema (through Caddy it does not).

**The release workflow.** Push a tag (`git tag vX.Y.Z && git push origin vX.Y.Z`; for a test of the workflow use `v0.0.1` and delete it afterwards, never a real version); `.github/workflows/release.yml` first checks that the `ci` workflow passed on the tagged commit (push the commit and wait for `ci` before pushing the tag), then runs `make release` and makes a draft GitHub release with the tarball, its `.sha256`, `MANIFEST` and `SHA256SUMS`. Review the draft and publish it by hand. `UPGRADES_FROM` in the `Makefile` is the oldest release this one upgrades from; raise it in a release that drops something older releases still need (a contract migration). It is `v2.0.0`, the first release (V4-27). `CODENAME` in the `Makefile` names the release; the Dashboard's Live tab shows it beside the version, so give each release its own.

From Windows, `tools/deploy.sh HOST` (or `make deploy HOST=user@vm`) does all of it: it runs `make release VERSION=<version>`, shows the tarball and its SHA-256 and waits for you to type the host name before anything leaves the machine, copies it to a new folder in `/tmp` with `scp`, and runs `install.sh upgrade` there. The version is the `vX.Y.Z` tag on the commit; a drill build names it instead with `VERSION=vX.Y.Z tools/deploy.sh HOST`. With neither, or with uncommitted changes, it stops before it builds anything. It does not check the contest calendar: see "When to deploy".

`install.sh upgrade` runs these in order and stops at the first problem, saying what was and was not changed:

1. **Release files, path and configuration names**: every file must match `SHA256SUMS`; the release must be built for this machine's processor; the installed version (from `/usr/local/lib/podium/MANIFEST`) must be at least the new release's `upgrades_from` and not newer than the new release (a downgrade is a rollback). An upgrade that stopped half-way is refused too: when the installed `podium-server` is not the binary `MANIFEST` names (the start failed after the install), or when `previous/MANIFEST` says this same release was already installed by an upgrade, a rerun would put the new binaries in `previous/` and lose the release to roll back to, so it stops before changing anything and names `sudo /usr/local/lib/podium/install.sh rollback`. Roll back first, fix the cause, then upgrade again. Then every variable the new example files list must be named in the matching `/etc/podium/*.env`. A missing required one stops the upgrade and is named with its file; a missing optional one is listed and keeps its default. Names only, never values.
2. **Judge drain**: `systemctl stop podium-judge`, graceful (see "Stopping the judge"): running jobs finish and report.
3. **Backup**: `podium-backup` runs now; the upgrade stops (and starts the judge again) unless a new local backup folder appeared.
4. **Keep the running release**: binaries, units, the sandbox slice drop-in (`isolate.slice.d/podium.conf`) and `MANIFEST` go to `/usr/local/lib/podium/previous/`, with the applied migrations, the backup folder and the time.
5. **Install**: binaries, units, the sandbox slice drop-in, scripts, Litestream configuration, backup and alert files of the new release, and the precompiled header for the judge (`podium-judge pch build`; a failure is a warning). Before v2.1.0 an upgrade did not install the slice drop-in, so a change to it reached a VM only on a fresh install; `tools/install-test.sh` now proves an upgrade and a rollback carry it.
6. **Start**: the server (migrations run now), wait up to 60 s for `/healthz`, then the judge; keep the release's `MANIFEST` as `/usr/local/lib/podium/MANIFEST`, with the install time, the binaries' hashes and the applied migrations added. If the judge's protocol differs from the server's (a half-done upgrade), the judge stops with "judge protocol N needed, this judge speaks M: install the same release on both" in `journalctl -u podium-judge`, and does not restart until you install one release on both.
7. **Verify**: `install.sh verify`, then it prints the backup folder and the rollback command.

Configuration files are never overwritten: add a new variable with `sudoedit` before running the upgrade again.

### Migration 0010 (v2.0.1): archived slugs

`0010_v201.sql` adds `archived_slug` to `problems` and `contests` and, for every problem and contest already archived, moves the slug to `<slug>-archived-<id>` (the slug cut so the whole fits 64 characters) and keeps the original in `archived_slug`. A row whose new slug is already used is left as it is (`archived_slug` stays empty), so the migration cannot stop the server from starting. It rebuilds no table.

- Before the upgrade, rehearse it as for any schema change (above): take the newest nightly backup, `podium-server migrate -db COPY -tests BACKUP/tests`, then look at the archived rows: `sqlite3 COPY "SELECT id, slug, archived_slug FROM problems WHERE archived = 1"`.
- **Rollback.** The previous server refuses a database that records a migration it does not know, so rolling back is the "Newer schema" case below: the backup taken just before the upgrade is restored and what was written since is lost. The migration itself loses nothing: no data is dropped, and the original slugs stay in `archived_slug`.

### Migration 0011 (v2.0.1): contest contact

`0011_v201_contact.sql` adds `contact_email TEXT NOT NULL DEFAULT ''` to `contests`. Nothing else changes and no row is rewritten. Rollback is the same as for 0010: restore the backup taken just before the upgrade.

### Migration 0012 (v2.0.1): theme preferences

`0012_v201_theme.sql` adds `editor_colours TEXT NOT NULL DEFAULT 'night'` and `theme_custom TEXT NOT NULL DEFAULT ''` to `users`. Nothing else changes and no row is rewritten; everyone starts on the Night editor colours with no custom theme. `theme_custom` holds a custom theme's two colours and contrast word as JSON; the server checks the shape and the browser derives the colours, so there is nothing to recompute after a restore.

- **Rollback.** The previous server refuses a database that records a migration it does not know, so rolling back is the "Newer schema" case below: the backup taken just before the upgrade is restored and what was written since is lost. The migration itself loses nothing.

### Migration 0013 (v2.0.2): deleted problems

`0013_v202_delete.sql` adds `deleted INTEGER NOT NULL DEFAULT 0`, `deleted_at INTEGER` and `deleted_by INTEGER` (the person, set to NULL if their account is erased) to `problems`. No row is rewritten: every problem starts undeleted.

- **Who can delete.** The owner may delete any problem; an admin only a problem that was never used (no contest row, no submission or run). Nobody may delete a problem while a contest holding it has not ended. Organisers and students cannot. Every delete writes one `problem_deleted` row to the site audit (Dashboard, History) with the person, the problem id and its original slug.
- **There is no restore.** A delete keeps the row, the revisions, the submissions and the contest rows, so ended contests, boards, results and a student's own history still read; it removes the working copy's tests and solutions. Blobs of an unused problem are freed by the blob cleanup; blobs of a revision a contest pins are kept. To keep a copy, download the pack first (the dialog offers it for a used problem).
- Before the upgrade, rehearse it as for any schema change (above): `podium-server migrate -db COPY -tests BACKUP/tests` on a copy of the newest nightly backup, then `podium-server check -db COPY -tests BACKUP/tests`.
- **Rollback.** The previous server refuses a database that records a migration it does not know, so rolling back is the "Newer schema" case below: restore the backup taken just before the upgrade. Anything deleted since is back, and everything else written since is lost.

### Migration 0014 (v2.0.2): function problems

`0014_v202_function.sql` adds `mode TEXT NOT NULL DEFAULT 'whole'`, `locked_top` and `locked_bottom` (a JSON object, default `{}`) to `problems` and `problem_revisions`, and `top_lines INTEGER NOT NULL DEFAULT 0` to `submissions`. No row is rewritten: every existing problem and revision reads as a whole-program problem and keeps its content hash, so nothing needs validating again and no contest pin moves.

- **Upgrade the judge with the server.** A function problem's composed file can be up to 72 KB (64 KB of the student's code plus a 4 KB locked top and a 4 KB locked bottom), and a v2.0.1 judge refuses any source over 64 KB. `install.sh upgrade` installs both binaries from one release; never run a v2.0.1 `podium-judge` against a v2.0.2 server. After the upgrade, run the sandbox check ("Verify the sandbox on the VM", above).
- **Rollback.** As for 0010 to 0012: the previous server refuses a database that records 0014, so rolling back means restoring the backup taken just before the upgrade. Function problems made since are lost with everything else written after it.

### Migration 0015 (v2.0.2): AI prompt versions

`0015_v202_prompts.sql` creates `ai_prompt_versions`, an insert-only table (triggers refuse update and delete) of the owner's saved prompt rules and the Preferences box, one row per save, restore or reset. It rewrites no row. Backups include it. See "Prompt source precedence".

- **Rollback.** The previous server refuses a database that records 0015, so rolling back means restoring the backup taken just before the upgrade.

### Migration 0016 (v2.1.0): kept sessions

`0016_v210_sessions.sql` adds `sessions.remember` (0 or 1, default 0) and `sessions.last_seen_at`. It rewrites no row: every session that exists at the upgrade is ordinary, so nobody is signed out or kept in by it. Every role starts on "Nobody", so no session changes until an owner chooses. Backups include it.

- **Rollback.** The previous server refuses a database that records 0016, so rolling back means restoring the backup taken just before the upgrade.

### Migration 0017 (v2.1.1): locked code setting

`0017_v211_locked_code.sql` adds `contests.locked_code`, one of `shown`, `folded` or `hidden`, default `shown`. Every existing contest is `shown`, so no student sees a change at the upgrade. Backups include it.

- **Rollback.** The previous server refuses a database that records 0017, so rolling back means restoring the backup taken just before the upgrade. Anything written after the upgrade is lost.

### Migration 0018 (v2.2.0): battles

`0018_v220_battles.sql` adds `problems.battle_allowed` and `problems.battle_topics`, a nullable `jobs.handler`, `users.leaderboards_hidden`, and the `battle_*` tables (rooms, players, problems, submissions, drafts, names, ratings, rating changes, rating adjustments, blocks). It is additive: no table is rebuilt and no existing row changes. Every existing job has a null handler, every problem is not allowed in battles, and no user is hidden from leaderboards. Backups include it.

- **Rollback.** The previous server refuses a database that records 0018, so rolling back means restoring the backup taken just before the upgrade. Anything written after the upgrade is lost.

### Migration 0019 (v2.2.0): graded contests and contest points

`0019_v220_points.sql` adds `contests.graded` (default 0) and the tables `contest_points_finals`, `contest_points_awards` and `contest_points_adjustments`. It is additive: no table is rebuilt and no existing row changes. Every existing contest reads `graded = 0`, so none earns points. Backups include it.

- **Rollback.** The previous server refuses a database that records 0019, so rolling back means restoring the backup taken just before the upgrade. Anything written after the upgrade is lost.
- **`points_on`.** One row of the `settings` table; points are on when there is none. The owner switches it with `PUT /api/admin/points/settings` (`{"points_on":false}`), and `GET /api/admin/points/settings` reads it. While it is off every points route answers 404 and the sweep does nothing; stored awards, finals rows and adjustments stay as they are. A change is written to the site audit as `points_switched`. `points_leaderboard_shown` (default off) shows the leaderboard to students.
- **The sweep.** The log task `points sweep` runs every 5 minutes, first a minute after start. It writes nothing for an ungraded contest and nothing before a contest is over for everyone (and revealed, when results are held). While a contest is in progress it computes at most one contest per run; otherwise it stops after 20 seconds and the next run goes on. A contest it fails to compute is retried at the next run and logged as `points: contest not computed`. After a restart it reads every graded contest once. A run that computed something logs one line, `points sweep computed=N contest_in_progress=true|false took_ms=...`; during an exam `computed` is never above 1.
- **Stopping it.** Switch `points_on` off (above); the next run does nothing. To stop the task itself, stop the server. Nothing the sweep wrote needs undoing, because awards only go up.
- **A contest's points look wrong.** The awards are in `contest_points_awards` (one row per student and contest, with `place`, `field` and `points`); a row is never lowered by the sweep. An integrity exclusion marks the row removed; reversing the decision clears it at the next run.

### Judge protocol 4 (v2.1.0): held claims

The judge now asks the server to hold an empty claim for up to 20 seconds, so a job starts the moment it is queued instead of up to 3 seconds later. This raises the judge protocol from 3 to 4.

- **Install the server and the judge together.** `install.sh upgrade` does, from one release. A mixed pair does not work, in either direction, and says so: a v2.1.0 judge against an older server stops with "claim: the server answered 400, so it runs an older release than this judge (protocol 4): install the same release on both", and an older judge against a v2.1.0 server stops with "judge protocol 4 needed, this judge speaks 3: install the same release on both". Both appear in `journalctl -u podium-judge`, and the judge exits with status 3, which its unit does not restart.
- **Timeouts.** The judge listener's read timeout is 60 s, its write timeout 5 min and its idle timeout 120 s; the judge's own HTTP client waits 5 min. All are well above the 20 s hold. The judge listener is not behind Caddy, and an SSH tunnel to a remote judge (see "Judge API listener") carries a 20 s hold without change.
- **Stopping.** `systemctl stop podium-server` ends held claims at once (they answer "no job") and does not use up the 10 s the web server gets to finish requests. Stopping the judge cuts a held claim one second after the stop, so a drain is not slowed; a job that was being handed out in that second is requeued when its 60 s lease runs out, as after a crash.
- **If it misbehaves,** nothing needs configuring: a held claim also looks at the queue every 2 seconds, so the worst case is what polling cost before. At most 64 claims are held at once; any more are answered "no job" at once and the judge waits its normal 2 to 3 seconds.

### Migrations 0020 to 0023 (v2.2.5): acceptance, unlimited submissions, bans and exam mode

- `0020_v225_acceptance.sql`: adds `problem_acceptances` for accepting validated AI drafts without review (tied to content hash, withdrawable, audited).
- `0021_v225_unlimited.sql`: adds `contests.unlimited_submissions` (default 0). Existing contests stay capped as configured.
- `0022_v225_bans.sql`: adds `bans` (scopes `site`, `contests`, `contest`, `battles`) and copies existing rows from `battle_blocks` into `battles` bans (filling empty reasons with "Copied from the battles block list"). `battle_blocks` is left unread until a later release.
- `0023_v225_exam.sql`: adds `contests.exam_mode`, `contests.exam_exit_limit`, `contests.exam_on_limit`, per-attempt exit and window columns on `contest_starts`, and the `exam_exits` and `exam_signals` tables.

All four migrations are additive and keep judge protocol 4. Rolling back to v2.2.0 restores the pre-upgrade backup and loses everything written since.

## Exam mode

An organiser enables exam mode in the contest editor before the contest starts, sets the exit limit (default 3, range 0 to 20) and chooses what happens when the limit is passed (`end` or `record`). Exam mode forces full screen, paste blocking, unselectable statement text (`block_copy`, "Block selecting and copying the statement") and tab/window rules on and locks the setting and limit once the contest starts; `exam_on_limit` can be switched between `end` and `record` before or during the contest. When `block_copy` is on (always on in exam mode, or chosen on another contest), students cannot select, copy, cut, drag or open a right-click menu on the statement or examples during the contest while the text stays real text for screen readers, zoom and browser find; Exempt lifts full screen only, not unselectable text, and in practice after the contest ends the statement selects normally.

During the contest, organisers of that contest, admins and owners open the **Exam** tab in the contest header (`/admin/contests/{id}/exam`, shown on Setup, Live, Results, Similar code and Exam whenever exam mode is on) to view every student's state (`not_started`, `in`, `ended_early`, `banned`, `finished`), exit count, allowed limit, signs and last exit time, and to undo false exits with a reason (all audited): **Let back in** (clears the early end, resets the exit count, sets 0 to 20 exits allowed with default 1, optionally adds 0 to 240 extra personal minutes, and pushes an event to unlock the student's screen), **Change exits allowed** (changes exits allowed on an open, non-exempt attempt to a whole number from exits already used to 20 without resetting the count), **Reset exits** (shown whenever exits used is above 0 or exits allowed differs from the contest limit; resets count and restores the contest limit), **Exempt from full screen**, or **Switch to record only**. Leaving full screen, hiding the page, or losing window focus for more than 300 ms counts as an exit (any mix at once counts once; a 1 s re-check catches a missed focus event). Every active exam cover unmounts the problem statement from the DOM until the student returns to the exam.

### Side panel check and suspicious flags (v2.2.7)

When a student in exam mode stays in full screen with a browser side panel open (so the page's aspect ratio falls below 95 percent of the screen's aspect ratio for 1 s), the page posts one suspicious flag (`side_panel`) with the viewport and screen dimensions (`page_w x page_h on screen_w x screen_h`). It counts no exit and never ends the attempt. Each contest has a live **Side panel check** (`panel_mode`, editable in Setup under Exam options and live on the Exam tab beside the limit control with a 10 to 500 character reason): **Flag for review** (`flag`, default until BYOD student laptops are measured in a mock exam; posts a flag without covering or hiding the statement), **Block and flag** (`cover`; hides the statement immediately on narrowing, shows a panel cover after 1 s and posts a flag), or **Off** (`off`; disables side panel checks and drops any active panel cover within a few seconds without a server restart). Each contest also has an **Incoming flags** policy (`flag_policy`, default **Review each flag**; or **Approve automatically** / **Disagree automatically**, which mark incoming flags `Approved (suspicious)` or `Disagreed` with an **Auto** badge and apply to future flags only).

On the **Exam** tab under **Suspicious flags**, pending flags sort first (newest first within each group), and students with pending flags appear under **Needs attention**. Up to 5 flags are stored per student per contest (a cap note appears once reached), at most one per 10 seconds. Contest organisers, admins and the owner can click **Approve flag** or **Disagree with flag** on pending rows (with a 10 to 500 character reason, audited). Once a flag is reviewed (either by a person or automatically by `flag_policy`), only admins and the owner see **Edit review** to change the recorded state with a new reason. If a false panel cover appears with no side panel open, staff either switch **Side panel check** to **Off** (or **Flag for review**) for the contest, or mark that student **Exempt from full screen** (which also lifts full screen and side panel checks). Do not upgrade the server during an exam: students on a page loaded before an upgrade keep the old client bundle until they reload.

A suspicious flag is evidence for staff to check with the student, never an automatic verdict, and it never changes exits, scores or standings. The student never sees a flag, its state or its review in the product UI, and switching **Side panel check** to **Off** per contest is the live no-rollback switch if a laptop or display causes false positives. The personal data export is separate and lists a student's own stored flags with their dimensions and state (without staff reasons, reviewer ids or `auto`), just as it lists integrity case decisions.

### False exits during an exam

If honest students are losing exits during a live exam (for example from lab notifications, browser prompts or assistive tools):

1. First switch the contest to **record only** on the Exam page. It applies at once with no deploy, so no more attempts end on the exit limit.
2. Then use **Let back in** for any student whose attempt already ended, or **Change exits allowed** to raise the allowance for open attempts.
3. Mark students who use assistive technology that moves window focus as **Exempt from full screen** before the exam starts.
4. Deploy only outside an exam window. A student page loaded before an upgrade to v2.2.6 does not count focus loss until it reloads, which fails safe.

Student states in an exam contest:

Precedence when several apply, highest first: Banned, Finished, Ended early, Other window, Out, Exempt or In.

| State | Server knows | What the student sees | Run and Submit |
|---|---|---|---|
| Rules | no start row | Rules: full screen required; leaving it is recorded; after N exits the attempt ends (or "exits are recorded" when on limit is `record`); the clock keeps running; paste is blocked; using AI or other people is not allowed; contest rules apply. Button "Start the exam" (enters full screen). If the browser cannot use full screen, a note tells the student to ask the organiser for an exemption after starting | not started |
| In | open window | The contest, with "Exits left: k" | allowed |
| Out | nothing (page only) | Cover screen: "You left full screen. The clock is still running. Exits left: k." Button "Return to full screen". | blocked by the page only; the server accepts a request already sent |
| Other window | `window_id` differs | "This exam is now open in another window." Button "Use this window instead" | refused, 409 `other_window` |
| Ended early | `ended_early_at` set | "Your exam ended because you left full screen more than N times. Your code is saved. Ask the person running the exam if this was a mistake." Read-only view of own code; refreshes when staff let them back in | refused (contest over) |
| Banned | live ban | The ban message, in place of the contest | refused |
| Finished | personal end passed | Existing ended page | refused |

## Mock exam before a graded exam

Run this once on the real lab machines before exam mode is used in a graded exam. Make a 20 minute practice contest with exam mode on, an exit limit of 3 and on limit `end`, and invite two or three volunteers on each browser. Check each row against the student states table above and the staff Exam page. Write the result and the date in your own notes.

| Check | Do this | Expect |
|---|---|---|
| Browsers | Repeat everything below on Windows with Chrome and with Edge | Same result in both |
| Start | Open the contest, read the rules, press "Start the exam" | Full screen starts, the state is In, "Exits left: 3" |
| Alt-tab | Switch to another program (including a windowed app over full screen) and back; also test a quick Alt-tab and back within 100 ms | Switching to a windowed app and staying away past 300 ms shows the cover and counts one exit; a brief flicker under 300 ms posts nothing |
| Windows + D | Press Windows + D and return | Cover screen shows, one exit counted |
| Desktop switch | Switch to another desktop with Win+Ctrl+Arrow and back | Cover screen "You left the exam window", one exit counted, "Return to the exam" restores the contest |
| Notification | Let a system notification appear and click it; then turn Do not disturb on (Windows + N on Windows, Focus in Control Centre on Mac) and repeat | Clicking a notification counts as an exit; with Do not disturb on, toasts stay quiet |
| Sleep | Close the lid or sleep the PC for a minute, wake it | The clock kept running; the student is Out until they return to full screen |
| Projector switch | Plug in or switch a projector, change display mode | Exit counted at most once per event; the student can return to full screen |
| Wifi drop | Turn wifi off for 30 seconds, then on | Code in the editor is kept; the exit is sent when the connection returns and counted once |
| Second tab | Open the contest in a second tab or window | The first shows "This exam is now open in another window"; "Use this window instead" moves it back; Run and Submit in the old one are refused |
| Limit | Leave full screen until the limit is passed | Ended early: own code read-only, Run and Submit refused |
| Let back | On the Exam page, let that student back with a reason | The student returns to In; the audit rows show the action and reason |
| Exempt | Mark one student exempt on the Exam page after they start | Their exam cover clears and they can work in a normal window |
| Ban | Ban one student mid-contest | They see the ban message in place of the contest |

If a row does not match, do not use exam mode in the graded exam; keep the screen and note the browser, Windows version and what happened.

## Upgrading to v3.0.0

v3.0.0 Sheru adds Safe Exam Browser (SEB) mode, additive migration `0025_v300_seb` (SEB columns on `contests`, `sessions.scope_contest_id`, `contest_starts.finished_at`, and tables `seb_runs`, `seb_students`, `seb_waivers`, `seb_flags`, `seb_file_fetches`), no new environment variables, and keeps judge protocol 4. Existing contests keep SEB mode off. After upgrading, `/healthz` reports version `v3.0.0` and schema `0025_v300_seb`, and the site footer shows `Sheru`. Because the previous release refuses a database that records migration `0025_v300_seb`, rolling back past the upgrade restores the pre-upgrade database backup and loses data written since; to disable SEB for a contest without rolling back, use **Contest controls -> Turn off SEB for everyone** on the Exam tab. Before scheduling the first live SEB contest, run a hidden test SEB contest on production with a Windows laptop and a Mac, then run a practice SEB contest with students one week ahead.

## Upgrading to v2.2.7

v2.2.7 adds additive migration `0024_v227_flags` (`contests.flag_policy` default `'review'`, `contests.panel_mode` default `'flag'`, and table `exam_flags`) and keeps judge protocol 4. After upgrading, `/healthz` reports schema `0024_v227_flags`. Because the previous release refuses a database that records migration `0024_v227_flags`, rolling back past the upgrade restores the pre-upgrade database backup and loses data written since; to disable side panel checks without rolling back, switch **Side panel check** to **Off** per contest on the Exam tab, and to disable the Java class archive without rolling back, set `PODIUM_JUDGE_JAVA_CDS=off` and restart `podium-judge`.

New variables:

| Variable | File | Default | Notes |
|---|---|---|---|
| `PODIUM_JUDGE_JAVA_CDS` | `/etc/podium/judge.env` | `on` | `on` or `off`. Optional; nothing needs adding to `judge.env`. Set to `off` and restart `podium-judge` to disable the Java class archive without rolling back. |

## Upgrading to v2.2.5

v2.2.5 adds migrations `0020_v225_acceptance`, `0021_v225_unlimited`, `0022_v225_bans` and `0023_v225_exam` and keeps judge protocol 4. Upgrading directly from `v2.1.1` also applies `0018_v220_battles` and `0019_v220_points` in the same upgrade: never upgrade during an exam week, `battles_on` starts off (no existing problem is marked allowed in battles, so `--accept-ai-drafts` is not needed when jumping directly from `v2.1.1`), `points_on` starts on, and existing contests stay ungraded, capped and non-exam. After upgrading, `/healthz` reports version `v2.2.5` and schema `0023_v225_exam`. A normal `sudo ./install.sh upgrade` follows the existing upgrade flow. To accept validated AI drafts without review into the battle pool during an upgrade from `v2.2.0`, pass all three options together:

```sh
sudo ./install.sh upgrade \
  --accept-ai-drafts /var/tmp/accept-ids.txt \
  --accept-reason "Reviewed for the next battle season" \
  --accept-by owner@college.edu
```

The id file has one problem id per line. Before using it, rehearse migrations on a copy of the latest backup and run the unpacked new release binary against that migrated copy: `sudo -u podium ./bin/podium-server battle-ai-drafts -db /var/tmp/rehearse/podium.db` (the ship script does this automatically in step 6 and saves the list to `cache/v2.2.5/battle-ai-drafts.txt`). Do not run the old installed `/usr/local/bin/podium-server` binary before upgrading, and do not run `battle-ai-drafts` against an unmigrated `v2.1.1` database. The installer takes its normal pre-upgrade backup and installs the release, then stops `podium-backup.timer`, Litestream and the server. It checks that `podium-server`, `podium-litestream` and `podium-backup.service` are inactive before it runs `accept-ai-drafts` and checks the listed ids against the battle pool. The judge is already stopped. During this window Litestream and the nightly backup timer are paused.

On success the installer starts the server and waits for health, starts the judge, fixes database group permissions, starts Litestream when configured, starts the backup timer, writes the installed manifest and verifies the installation. Litestream starts a new B2 history from the offline database writes. Point-in-time restore across this upgrade window is unavailable. A `podium-check` alert that Litestream is inactive during the window is expected. After the upgrade, the next `sudo /usr/local/lib/podium/podium-check restore-proof` checks the new B2 snapshot.

If the installer stops after step 5 or while accepting the ids, use the exact `upgrade-finish` command it prints. It includes the file, reason and owner values from the upgrade command. For example:

```sh
sudo ./install.sh upgrade-finish \
  --accept-ai-drafts /var/tmp/accept-ids.txt \
  --accept-reason "Reviewed for the next battle season" \
  --accept-by owner@college.edu
```

`upgrade-finish` only runs for the unpacked release recorded in `/usr/local/lib/podium/previous/MANIFEST`. Stop `podium-server` before running it. Every step 6 recovery message starts with:

> Stopped now: podium-server, podium-judge, podium-litestream (backups to B2 are paused), podium-backup.timer. The site is down.

| Failure point | Database | What to do |
| --- | --- | --- |
| A unit is still active, or the exclusive database lock is refused | Old schema, untouched | Check `sudo systemctl status podium-server podium-litestream podium-backup`. Rerun the printed `upgrade-finish` command, or roll back with `sudo /usr/local/lib/podium/install.sh rollback`. |
| The ids, reason or owner cannot be used before migration | Old schema, untouched | Fix the input, rerun the printed command, or roll back with `sudo /usr/local/lib/podium/install.sh rollback`. |
| Migration, database check or acceptance returns exit 2 after it starts | The migration may be applied; acceptance did not complete | Read the printed error, fix the cause and rerun the printed `upgrade-finish` command. If the upgrade cannot be completed, roll back. |
| Some ids are refused after migration | Migrated; accepted problems are kept | Fix the refused ids and rerun the printed `upgrade-finish` command. A rollback is also available. |
| The battle pool check fails | Migrated; accepted problems are kept | Use the listed ids to correct the problem or id file, then rerun `upgrade-finish`; otherwise roll back. |
| The server health check or final verification fails | Migrated; accepted problems are kept | Read `sudo journalctl -u podium-server -n 50`, fix the cause and finish the upgrade, or run `sudo ./install.sh rollback`. |

Rollback restores the step 3 pre-upgrade backup. It removes the acceptances and every other write made since that backup. Rolling back only the binaries does not work. Both rollback branches in `deploy/install.sh` share `stop_for_rollback` (stops `podium-backup.timer`, `podium-judge`, `podium-litestream` and `podium-server`) and `start_after_rollback` (starts `podium-server`, waits for `/healthz`, starts `podium-judge`, starts `podium-litestream` only when configured, and starts `podium-backup.timer`).

### Reviewing AI drafts for the battle pool

Run the v2.2.5 ship script without acceptance options first. It rehearses the migration on a copy of the newest backup and writes the eligible draft list to `cache/v2.2.5/battle-ai-drafts.txt`. Review that output, then put one problem id per line in `cache/v2.2.5/accept-ids.txt`. Do not add ids that are not in the reviewed list.

Set `PODIUM_OWNER_EMAIL` in the shell that runs the ship script. Rerun it with `-AcceptIds cache/v2.2.5/accept-ids.txt -AcceptReason "<review reason>"`. The script copies the ids file to the server and passes the owner email as `--accept-by`. Without both options, the upgrade follows the normal path and writes no acceptances.

During the acceptance window, `podium-backup.timer`, Litestream and `podium-server` are stopped. The nightly backup and Litestream replication are paused while the database is migrated and updated. A `podium-check` alert that Litestream is inactive during this window is expected. After the server starts, Litestream begins a new B2 history; run `sudo /usr/local/lib/podium/podium-check restore-proof` to check the new snapshot.

Use the failure table above if step 6 stops. It names the stopped units and prints the matching `upgrade-finish` command with the requested ids, reason and owner. A rollback restores the pre-upgrade backup and loses everything since it, including accepted drafts.

## Upgrading to v2.2.0

v2.2.0 adds battles and contest points. It adds migrations `0018_v220_battles` and `0019_v220_points` and keeps judge protocol 4 and the job kinds a v2.1.1 judge claims, so a judge that keeps running for a moment during the upgrade still works. Upgrade with `sudo ./install.sh upgrade` as in "Upgrade", then check that `/healthz` shows version v2.2.0 and schema `0019_v220_points` and that `podium-judge selftest` passes as for v2.1.1.

- **Never upgrade during an exam week.** Pick a week with no graded or important contest, so a rollback can never cost exam work.
- **Battles start off.** `battles_on` is off after the upgrade; the owner turns it on in Dashboard, Ratings. Contest points are on (`points_on`), but no contest earns points until an organiser makes a new contest graded: every contest that started before the upgrade stays ungraded.
- **To stop a feature, use its switch first.** Turning `battles_on` or `points_on` off hides that feature at once (its routes answer 404) and keeps its data. Reach for a rollback only if the server itself is broken.
- **Rollback is the pre-upgrade backup.** The previous server (v2.1.1) refuses a database that records 0018 or 0019, so `sudo ./install.sh rollback` restores the backup taken just before the upgrade, and everything written since is lost, contest work included: submissions, runs, drafts, settings, new problems, battles and points. Rolling back the binaries alone does not work.

## Upgrading to v2.1.1

v2.1.1 adds migration `0017_v211_locked_code` and keeps judge protocol 4. Upgrade with `sudo ./install.sh upgrade` as in "Upgrade", then run the checks of step 5 under "Upgrading to v2.1.0": `/healthz` shows version v2.1.1 and schema `0017_v211_locked_code`, and `podium-judge selftest` ends `PASS: all 23 programs`, with the hello worlds now printed first. Display names are cleaned at each person's next sign-in, so nothing else changes in the database at the upgrade.

**Rollback is the pre-upgrade backup.** The previous server (v2.1.0) refuses a database that records 0017, so `sudo ./install.sh rollback` restores the backup taken just before the upgrade, and everything written since is lost: submissions, runs, drafts, settings and new problems. The cut-off for that choice is the one for v2.0.2 below. Rolling back the binaries alone does not work.

## Upgrading to v2.1.0

v2.1.0 adds migration 0016 and judge protocol 4 (both above). Steps, in this order:

| Step | What |
|---|---|
| 1. Deploy window | As for v2.0.2: no contest is published for the next 48 hours, none runs, and no submission is waiting ("When to deploy"). `podium-check status` shows Litestream ok before you start. |
| 2. Look at `judge.env` | A line `PODIUM_JUDGE_LANES=2` pins two lanes, whatever the machine; empty the value to let the judge follow the vCPUs. A lane count above the machine's vCPUs is refused at start. A line `PODIUM_JUDGE_PCH=off` (a machine installed from a v2.1.0 pre-release) keeps the header off: remove the line or set it to `on`. |
| 3. Upgrade | `sudo ./install.sh upgrade` as in "Upgrade". It installs the server and the judge from one release (protocol 4: a mixed pair stops with "install the same release on both"), takes the pre-upgrade backup, installs the sandbox slice drop-in, and builds the precompiled header (`podium-judge pch build`, about 4 s, with the judge stopped). A failed header build is a warning, not a stop. |
| 4. New variables | The upgrade lists each new optional variable that your env files do not name and uses its default: `PODIUM_JUDGE_MEMORY_BUDGET_MB` (chosen from the machine), `PODIUM_JUDGE_ASYNC_REPORTS` (`off`), `PODIUM_JUDGE_PCH` (`on`), `PODIUM_QUEUE_END_ORDER` (`on`), `PODIUM_CPU_PROFILE` (none), `PODIUM_STANDINGS_ENCODE_ONCE` (`off`). Nothing needs adding. |
| 5. Checks | `sudo ./install.sh verify`; `curl -s 127.0.0.1:8080/healthz` shows version v2.1.0 and schema `0016_v210_sessions`; read the judge start line (`journalctl -u podium-judge -n 50 \| grep "starting podium-judge"`: `lanes`, `budget_mb`, `sandbox_cap_mb`); run `podium-judge selftest` with the judge stopped ("Verify the sandbox on the VM"), which must end `PASS: all 23 programs`; send the alert test ("Alerts"); run the canary (below). |

**What changes for people.** C++ that includes `<bits/stdc++.h>` compiles faster (heavy programs 2,797 ms to 829 ms on the test VM); verdicts are the same. Every role starts on "Nobody" for staying signed in, so nobody is kept signed in until an owner chooses.

**Switching the header off.** Set `PODIUM_JUDGE_PCH=off` in `/etc/podium/judge.env` and restart the judge. After an apt upgrade of g++, run `sudo podium-judge pch build`.

**Rollback is the pre-upgrade backup.** The previous server refuses a database that records 0016, so `sudo ./install.sh rollback` restores the backup taken just before the upgrade and everything written since is lost. The rollback cut-off is the one for v2.0.2 below. The header directory stays on disk and the previous judge never looks at it.

## Upgrading to v2.0.2

v2.0.2 adds migrations 0013, 0014 and 0015 (above). Steps, in this order:

| Step | What |
|---|---|
| 1. Deploy window | No contest is published for the next 48 hours, none runs, and no submission is waiting. `podium-check status` shows Litestream ok before you start. |
| 2. Upgrade | Run `sudo ./install.sh upgrade` as in "Upgrade". It installs the judge and the server from one release: **the judge binary must be upgraded with the server**, because a v2.0.1 judge refuses the larger composed files function problems send. It takes the pre-upgrade backup first. |
| 3. Checks | `sudo ./install.sh verify`; `curl -s 127.0.0.1:8080/healthz` shows version v2.0.2 and schema `0015_v202_prompts`; send the alert test ("Alerts"); run the canary (below). |
| 4. Go or no-go | Decide within 2 hours of the upgrade, before students are told. |

**Rollback is the pre-upgrade backup.** The previous server refuses a database that records 0013, 0014 or 0015, so `sudo ./install.sh rollback` restores the backup taken just before the upgrade and everything written since is lost.

**Rollback cut-off.** Roll back only until the go or no-go deadline (2 hours after the upgrade) or the first student submission on v2.0.2, whichever comes first. `install.sh rollback` prints the number of submissions and runs it would lose. After the cut-off, fix forward only: write the fix, test it and upgrade again.

**The canary.** One problem is kept for checking deploys: a function problem that has a permanent hidden practice contest around it, created once and never deleted, so deploys leave no deleted rows behind. After an upgrade the owner presses Run once in each of C++17, Java 21, Python 3 and JavaScript on it, and each must give the expected output. There is no write script for production: test sign-in exists only in testing mode, and every write on production leaves a permanent row.

**Toolchain parity.** Before the release, record the output of `g++ --version`, `javac -version`, `python3 --version` and `node --version` on production and on the host where the release was rehearsed. They must match (same Ubuntu release, `install.sh packages`); if they do not, bring the rehearsal host in line and rehearse again.

**Ended contests.** "Update students now" on an ended contest changes its final scores when the new revision's points differ. The dialog lists the problems and the number of students affected and asks twice. The row "A problem was edited after the contest ended" in "Running a contest" has the steps.

The owner's release checklist is a script kept outside the repo; it runs the checks and the upgrade over SSH.

## Holding the compilers

A gcc, JDK, Python, Node or isolate update can change how fast a reference runs or, rarely, a verdict. Before a contest season, stop apt from moving them:

```sh
sudo ./install.sh hold        # apt-mark hold on the compilers, runtimes and isolate
apt list --upgradable         # they show as held back; apt upgrade leaves them
sudo ./install.sh unhold      # outside a contest season, to take their updates
```

After an update of any of them: `sudo systemctl restart podium-judge` (it reports the new toolchain at start, in the server log), then `podium-judge selftest` (above), then validate the problems of the next contest again from Problems. Holding also holds their security updates: unhold between seasons. `install.sh verify` warns while nothing is held.

## Rollback

`sudo ./install.sh rollback` uses what the last upgrade kept in `/usr/local/lib/podium/previous/` and works once per upgrade.

| Case | What happens |
|---|---|
| Same schema (the upgrade applied no migration) | stop the judge (gracefully) and the server, put the previous binaries, units and sandbox slice drop-in back (a release that predates the kept drop-in leaves the current one in place), start the server, wait for `/healthz`, start the judge, start Litestream (when configured) and `podium-backup.timer`, verify |
| Newer schema (the upgrade applied a migration the previous server does not know, so it would refuse to start) | it names the backup taken just before the upgrade and what is lost: everything written since that backup, with the count of submissions and runs, plus sign-ins, drafts, clarifications and settings. It also counts the accounts erased with `podium-server forget-user` since that backup: the restore brings their data back, so after the rollback it writes the forget-user commands to run again to `/var/tmp/podium-rollback-forget-<time>.<random>.txt` (root only, since it holds addresses) and prints the name. You type `ROLLBACK` to go on. The backup is restored into a scratch folder and checked by the previous binary; the current database folder is kept as `db.before-rollback-<time>` (the nightly backup deletes it after `PODIUM_BACKUP_KEEP_DAYS`, 14 by default); the backup goes in place (folder group podium, mode 2770, files 660, so Litestream can write), missing test files are copied back, the previous binaries start, Litestream starts a new history |

Both cases are rehearsed on the VM before the first contest and before each schema-changing release (`docs/RUNBOOK.md`, "Proving the safety net"), with builds named so they never share a name with a real release (for example `v3.0.90` installed, `v3.0.91` with the same schema, `v3.0.92` with one extra migration file that is never committed). The new-schema build is made with `make package VERSION=v3.0.92 UPGRADES_FROM=v3.0.90`: `package` is `release` without `make check`, whose migration tests list the real migrations and fail on that tree by design. Not yet proven on the VM: the drill has not run.

## Backups

Three copies, all installed by `install.sh` (steps `litestream` and `backup`). The two buckets belong at two different providers, so one account problem never takes both:

| | Litestream | Nightly backup | Offsite nightly copy (V3-30) |
|---|---|---|---|
| What | the database | the database and the test files | the same night's folder, as one `<stamp>.tar.gz` |
| Where | the bucket in `/etc/podium/litestream.env` (off the VM) | `/var/backups/podium/<date>` on the VM (podium only, 700) | the bucket in `PODIUM_OFFSITE_*` of `/etc/podium/backup.env` (off the VM) |
| How often | every change, uploaded every 10 s | every night about 03:15 UTC, and on demand | right after each nightly backup passes its check |
| Kept | 14 days of history (a daily snapshot plus every change since) | 14 days | the bucket's lifecycle rule (30 days) |
| Restores | the newest state, or any moment in the 14 days | that night's state | that night's state, with the test files |
| Protects against | losing the VM or its disk | a bad change (a wrong rejudge, a deleted contest), a damaged database | losing the VM and its test files; losing the Litestream provider |

Test files and program sources are not in the Litestream bucket: they live in `/var/lib/podium/tests`, named by SHA-256, and the database only refers to them. The nightly backup copies them as hard links, so 14 nights cost little more than one. Without the offsite copy they stay on the VM only (V3-10): losing the VM's disk loses every test file, and the problem packs have to be imported again. With it, `podium-restore offsite` brings back the database and the test files together. Submitted code is safe either way, since the database holds every submission's source.

The offsite key works like the Litestream one: the archive is made by `tar` as podium with an empty environment and streamed to `rclone` running as `podium-backup`, which alone holds the key. The script never deletes in that bucket, so its key can be one without delete permission, and a VM taken over cannot erase the archives.

Backups hold every student's code and the session table, so they are private: the backup runs with umask 077 (`UMask=0077` in the unit, `umask 077` in the script), `/var/backups/podium` is mode 700, and the files are readable by the podium user only. The judge cannot read them.

**The bucket keys are out of the server's reach (D116).** A process can read the environment of any other process of its own user from `/proc`, so a server taken over as user podium could read keys from a backup process running as podium. Litestream therefore runs as its own user, `podium-backup` (in group podium, so it can write the database folder, which is mode 2770; the server keeps the database files mode 660). The nightly backup unit runs as root and splits the work: the copy and the check run as podium with an empty environment, and only the heartbeat ping runs as `podium-backup` with the heartbeat URL. `install.sh upgrade` creates the user and moves Litestream's state to it.

Disk snapshots from your VM provider are a fine addition but not a replacement: they usually live in the same account as the VM.

### Set up the bucket (Backblaze B2)

1. Create a B2 account, then Buckets, Create a Bucket: private, default encryption on. In the bucket's lifecycle settings choose "Keep prior versions for this number of days" with 7 (Litestream keeps its own history and deletes what it no longer needs; the 7 days keep anything deleted from a taken-over VM recoverable for a week, at the cost of a week of old files).
2. Application Keys, Add a New Application Key: access to that bucket only, Read and Write. Copy the keyID and the applicationKey (shown once).
3. `sudoedit /etc/podium/litestream.env`: the key ID, the key, the bucket, a path such as `podium`, and the endpoint and region from the bucket's page.
4. `sudo systemctl restart podium-litestream`, then `journalctl -u podium-litestream -n 30`: the start-up check lists every variable as `set`, and Litestream logs its first snapshot and then a sync every 10 s while the database changes.
5. Prove it: `sudo /usr/local/lib/podium/podium-restore litestream /var/tmp/restore-check` restores the newest copy from the bucket and checks it; then `sudo rm -rf /var/tmp/restore-check`.

Litestream has only been rehearsed against a local file replica so far; the first restore from your bucket in step 5 is the real test; repeat it once a term with `podium-check restore-proof` (see "Alerts"). If the first sync fails with an error about checksums or a header the provider does not support, note the exact message: Litestream 0.5 has per-provider options (`sign-payload`, `require-content-md5`) under the replica in `/etc/litestream.yml`.

**B2 transaction caps.** A free B2 account allows 2,500 class C calls (listings) a day; once the cap is hit, B2 refuses listings until midnight UTC, so `podium-check` reports "bucket unreachable" and a restore fails, while uploads go on. The measurement (PF-11, real Litestream 0.5.16 and the real scripts against a counting fake S3, with a write load of 2 to 3 commits a second standing in for a contest; a few clock jumps make the load figures good to about 20 %):

| Source | List calls |
|---|---|
| Litestream with the 0.5 default levels (30 s, 5 min, 1 h), database written | about 3 per 30 s, about 9,000 a day |
| Litestream, database idle | about 17 an hour, about 410 a day |
| Litestream start | 22 each |
| Litestream L0 clean-up (`l0-retention-check-interval: 1h`) | 2 an hour |
| `podium-check`, every 15 minutes | 2 a run (1 if the offsite bucket is at another provider), at most 192 a day |
| `podium-backup`, nightly offsite upload | 1 |

The biggest source was level 1 compaction, so `/etc/litestream.yml` sets `levels:` to 15 minutes, 1 hour and 6 hours: about 460 a day under constant writes, 650 with `podium-check` and the backup. The newest 15 minutes of changes stay as small level 0 files; restores work as before. `tools/b2-calls-test.sh` (in `make check`) counts one simulated day of this schedule and fails above 1,000. A deploy installs the file and restarts Litestream; check `journalctl -u podium-litestream` shows "compaction monitor" lines with `interval=15m0s`. Restores, `restore-proof` and repeated restarts add to the count, so on a day of heavy testing raise the cap in B2's "Caps and alerts" page, or wait for the reset. Read the daily report by call type in B2 the day after a contest to confirm the real class C count.

**Hidden files and list version.** The lifecycle rule keeps every file Litestream deletes as a hidden version for 7 days, so the level 0 folder holds a few live files and thousands of hidden ones (6 and 2,784 on production, 2026-12-14). B2 can answer an S3 list v1 page that holds only hidden files as "truncated" with no files and no marker, which rclone cannot page past (`s3 protocol error: received listing v1 with IsTruncated set, no NextMarker and no Contents`). Until v2.2.7 `podium-check` listed with v1, the default rclone picks for an `Other` provider, and alerted "bucket unreachable" about every other night, resolved on the next run. It now lists with v2 (`RCLONE_CONFIG_LS_LIST_VERSION=2`), which pages by continuation token; the number of list calls is the same. Litestream itself lists with v2 and was never affected.

### Nightly backup

`podium-backup.timer` runs `/usr/local/lib/podium/podium-backup` as root, which splits the work between users podium and podium-backup (see "The bucket keys are out of the server's reach" above). Each run writes `/var/backups/podium/<UTC date and time>/` with:

- `podium.db`: an online copy (SQLite's backup API, safe while the server writes);
- `tests/`: hard links to every test file and source (a real copy if `/var/backups` is on another filesystem);
- `check.txt`: the output of `podium-server check` on the copy. A copy that fails its check is discarded and the unit fails.

It then points `latest` at the new backup and deletes those older than 14 days (`PODIUM_BACKUP_KEEP_DAYS` in `/etc/podium/backup.env` changes that).

| Task | Command |
|---|---|
| Back up now (before an upgrade, before a contest) | `sudo systemctl start podium-backup` |
| See the last run | `systemctl status podium-backup` or `journalctl -u podium-backup -n 20` |
| See when it runs next | `systemctl list-timers podium-backup.timer` |
| List backups | `ls -l /var/backups/podium` |

### Restore

`podium-restore` (installed by the `backup` step in `/usr/local/lib/podium`; `tools/restore.sh` in a checkout) restores into a new scratch directory and runs `podium-server check -hash` on the result; it never touches the live data.

```sh
R=/usr/local/lib/podium/podium-restore
sudo $R nightly /var/backups/podium/latest /var/tmp/restore     # a nightly backup
sudo $R litestream /var/tmp/restore                             # newest from the bucket
sudo $R litestream-at 2026-10-18T14:30:00Z /var/tmp/restore     # the bucket, at a moment
sudo $R offsite /var/tmp/restore                                # newest nightly archive offsite
sudo $R offsite /var/tmp/restore 2026-10-29T031500Z.tar.gz      # a named one
```

The offsite form reads `PODIUM_OFFSITE_*` from `/etc/podium/backup.env` (`PODIUM_BACKUP_ENV` names another file) and is the one to use when the VM is gone: on a new VM, install, copy `backup.env`, run it, then put the result in place. `tools/offsite-test.sh` rehearses the upload and this restore against a local stand-in bucket (`tools/fake-s3.py`), on Linux or WSL2, as a normal user.

The Litestream forms take the test files from `/var/backups/podium/latest/tests` unless a third argument names another folder. `LITESTREAM_CONFIG` and `LITESTREAM_ENV` name another Litestream configuration and environment file than `/etc/litestream.yml` and `/etc/podium/litestream.env`, for a restore on a machine laid out differently; never set them on the VM. Putting a restored copy in place of the live data is in `docs/RUNBOOK.md`, "Restoring from a backup".
