# podium

A self-hosted platform for weekly programming contests at a college. Students sign in with their college Google account, solve problems in C++, Java, Python or JavaScript, and get IOI-style partial scores from a sandboxed judge. A live leaderboard freezes near the end and is revealed afterwards. Contests support exam mode (full screen, exit limits, unselectable statement text, statement hiding under covers, side-panel suspicious flags with staff review and live `panel_mode`, one window at a time, and a staff Exam page) and unlimited submissions with a minimum wait between submits. Organisers write problems by hand, from a problem pack, or with an AI assistant that uses a temporary key; admins and owners can accept validated AI drafts without review. Only people on the sign-in list get in; admins and the owner manage accounts, bans, and personal data exports on the Dashboard.

Everything runs on one small Linux VM (Ubuntu 24.04, amd64 or arm64). The design floor is 2 GB of RAM, so every dependency has to fit there; production is a Google Cloud e2-standard-2 with 2 vCPUs and 8 GB. A 700 student k6 load test on a 2 vCPU, 8 GB test VM (2026-11-14) gave a p95 of 276 ms with no failed requests (`docs/OPERATIONS.md`, "Replay corpus and speed comparison").

Status (2026-12-17): `v2.2.6` Billota is live on a Google Cloud VM at [podium-sst.tech](https://podium-sst.tech) (V4-26, see `docs/OPERATIONS.md`, "Google Cloud"). `v2.2.7` (unselectable statement text, exam cover statement hiding, side-panel suspicious flags with staff review and live `panel_mode`, `javac` AppCDS class archive, Litestream B2 list-v2 fix, and internal security audit fixes) is built on `main` and ready for the owner's release ship. `CHANGELOG.md` lists what changed in each release, and `docs/` describes the code on `main`.

**Version names.** Releases are numbered from `v2.0.0`. The builds before it were never released, and the docs give them `v1.x` names:

| Name in the docs | Earlier name | What it was |
|---|---|---|
| v1.0 | v1 | Milestones M0 to M7, the first build |
| v1.1 | v2 | Phases P0 to P6 |
| v1.2 | v3 | The refactor and cuts, stages A to D |
| v1.3 | v4 | Four roles, sign-in by a list, the Dashboard, the profile, the landing page |
| v1.4 | v4.01 | Contest updates and judge recovery |
| v2.0.0 | | First release, Billota, 2026-11-04 |

Decision ids keep their old prefixes (`V3-12`, `V4-27`), and so do migration file names (`0001_v3.sql`): code and records point at them.

## How it fits together

```mermaid
flowchart LR
  Browser["Browser (students and staff)"] -->|HTTPS| Caddy["Caddy (TLS, timeouts, body limits)"]
  Caddy -->|"127.0.0.1:8080"| Server["podium-server (API, SSE, embedded web app, queue)"]
  Server --> SQLite["SQLite (WAL)"]
  SQLite --> Litestream["Litestream (continuous replica)"]
  Litestream --> B2["Backblaze B2"]
  Judge["podium-judge (judge user, no DB access)"] -->|"127.0.0.1:8081 HTTP + token"| Server
  Judge --> Isolate["isolate (fresh sandbox per compile and test)"]
```

### Tech stack

| Layer | Choice | Why |
|---|---|---|
| Server | Go (`net/http` standard library, static binary) | Fits comfortably inside the 2 GB RAM floor, embeds the built web app, and deploys as one binary with no runtime dependencies. |
| Judge sandbox | `podium-judge` + [isolate](https://github.com/ioi/isolate) | Separates untrusted code execution under a dedicated `judge` user with no database access, using namespaces, cgroups and rlimits per compile and per test. |
| Database and backups | SQLite in WAL mode + Litestream + nightly backup | Single-file ACID storage with no database daemon on a small VM, continuous streaming replication to Backblaze B2, and a local plus offsite nightly copy. |
| Web app | Svelte 5 + Vite | Compiles to small static assets embedded in `podium-server` within a 120 kB gzip student first-load JS budget, with exam and staff screens lazy-loaded. |
| Reverse proxy | Caddy | Automatic HTTPS certificates, compression, header and body timeouts, and per-route request body size limits in front of loopback `podium-server`. |
| Process management | systemd | Dedicated units (`podium-server`, `podium-judge`, `podium-litestream`, `podium-backup`, `podium-check`) with cgroup memory caps, `LimitNOFILE=65536`, and ordered restarts. |

### Repository layout

| Part | What it is |
|---|---|
| `server/cmd/podium-server` | Go web server: JSON API, live updates, the embedded web app, the judge queue. SQLite in WAL mode. |
| `server/cmd/podium-judge` | Go judge worker. Pulls jobs from the server's loopback judge API and runs every compile and run inside [isolate](https://github.com/ioi/isolate). Never touches the database. |
| `web/` | Svelte 5 single-page app, built to static files and embedded in the server binary. |
| `deploy/` | `install.sh`, systemd units, Caddyfile, backup/restore/check scripts for the VM. |
| `problems/` | Example problem packs that pass validation. |
| `tools/` | Scripts behind `make dev-test`, `make sandbox-test`, `make calibrate` and `make check`. |

Details and the reasoning behind each choice: `docs/ARCHITECTURE.md`.

## Run it locally (Windows)

The web app always runs natively on Windows. The judge needs Linux, so it runs in WSL2; `make dev-test` runs the server there too, `make dev` runs it on Windows. On Linux the same targets work, using `sudo` where they need root.

Prerequisites:

| Tool | Install |
|---|---|
| Go 1.27+ | `winget install GoLang.Go` |
| Node 22.12+ | `winget install OpenJS.NodeJS.LTS` |
| GNU make | `winget install ezwinports.make` |
| Git Bash | comes with Git for Windows; `make` runs its recipes in it, so start `make` from PowerShell or Git Bash. If Git is not in `C:\Program Files\Git`, pass `make GIT_BASH=<path to Git\bin\bash.exe>` |
| WSL2 Ubuntu 24.04 (for the judge) | `wsl --install -d Ubuntu-24.04` |

First, once: set up the judge in WSL2 from the repository folder:

```sh
wsl -d Ubuntu-24.04 -u root -- bash deploy/install.sh packages isolate testlib users
```

This installs the compilers, isolate, `testlib.h` for custom checkers, and the `podium` and `judge` users.

### 1. Try it with no keys: `make dev-test`

`make dev-test` runs the server, the judge and the web app in testing mode (`PODIUM_MODE=testing`): no Google client, no secrets, no `.env` file. The server and judge run in WSL2 with their state in `/var/tmp/podium-dev`; Vite runs on Windows.

1. `make dev-test`, then open http://localhost:5173.
2. Sign in from the form with any email and a role (choose Organiser, Admin or Owner to see Contests and Problems; Admin or Owner for the Dashboard). A banner on every page says this is testing mode.
3. Import a pack: zip a folder from `problems/` and choose Import pack, then Validate.
4. Choose "Try as a student" to run and submit code against it.

It listens on loopback only and is not for real contests. Details, and `npm run test:live` for browser tests against this stack: `docs/OPERATIONS.md`, "Run locally without any keys".

### 2. Develop with Google sign-in: `make dev`

1. Copy `server/.env.example` to `server/.env` and fill it in: `PODIUM_MODE=dev`, `PODIUM_BASE_URL=http://localhost:5173`, your Google address as `PODIUM_OWNER_EMAIL`, a random `PODIUM_SESSION_SECRET` (`openssl rand -base64 48`), a Google OAuth client with redirect URI `http://localhost:5173/api/auth/google/callback` (steps in `docs/OPERATIONS.md`, "Google sign-in"), and an empty `PODIUM_JUDGE_TOKEN` (dev mode then uses the testing token). The file is git-ignored; never commit it.
2. `make dev` starts the Go server on port 8080 (judge API on 8081) and the Vite dev server on port 5173 (which proxies `/api` and `/healthz` to Go). Open http://localhost:5173.

`make dev` does not start a judge, so validations wait in the queue; use `make dev-test` to exercise validation.

### 3. Production

See "Deploy to the VM" below: production mode is the default and requires every value.

### Check the sandbox

`make sandbox-test` runs the hostile-program suite and the acceptance tests (validating the example packs, then breaking one output; submitting each verdict in every language; making outputs; making inputs for the AI wizard's drafts) inside isolate in WSL2. `make calibrate` prints timing tables for the machine.

Other targets: `make help`.

## Checks

`make check` runs what the CI check jobs run: `gofmt`, `go mod tidy -diff`, `go vet`, Go tests, `svelte-check`, ESLint, Vitest, the `install.sh` unit checks (`tools/install-test.sh`) and the deploy script checks (`tools/deploy-test.sh`). CI runs the Go tests with the race detector (`go test -race`, split over four runners), and also runs the size budget, the mocked Playwright suite (`cd web && npx playwright test --grep-invert "pixel baselines"`) and the sandbox suite. The pixel baselines run only on the owner's machine, because their references live in the git-ignored `cache/`. Run `make check-secrets` (or install it as a hook with `make hooks`) before committing.

`web/tests/fixtures` holds the JSON the server sends on the core path of a contest, recorded by the Go test `TestMiniContest`. That test fails when a response stops matching its file; when the change is meant, rewrite the files from `server/` with `PODIUM_GOLDEN=1 go test -run TestMiniContest ./internal/httpapi`. Vitest (`web/src/lib/fixtures.test.ts`) checks the web app's API types against these files, and svelte-check checks the Playwright mocks against them (`web/tests/mocks/server.ts`).

## Screen audit

`make audit` (V201-16) visits every screen listed in `web/tests/audit/screens.ts` against the mocked API at 375, 768, 1024 and 1440 px in light and dark. Each screen, width and theme gets a full-page screenshot, a horizontal-overflow check, axe (the WCAG 2.2 A and AA rules of the accessibility baseline) with its state open, and, for a state with a dialog, a check that focus lands on an element in the page, not on `body`, after Escape. It runs on its own Vite port (5392) and is not part of `npm test`, the normal Playwright run or CI. The run exits non-zero when any check fails, and always writes `cache/audit-<date>/REPORT.md` (a table per screen, the axe violations with their targets, totals) next to `<screen>-<width>-<theme>.png`. To audit a new screen or state, add one entry to `screens.ts`: a name, a route, the mock, and optional steps that reach the state.

## Build a release

`make release` (on a commit tagged `vX.Y.Z`, or `make release VERSION=vX.Y.Z` on any other commit: a release must be named `vX.Y.Z`; `ARCH=arm64` builds for an ARM VM) runs the checks, builds the web app, embeds it, cross-compiles both binaries for Linux with `CGO_ENABLED=0`, and writes `release/podium-<version>.tar.gz` containing `bin/`, `env/` (the example env files), `install.sh`, the systemd units, the Caddyfile, `litestream.yml`, the example env files for Litestream, the nightly backup and alerts, and the backup, restore, alert and health-check scripts in `backup/`. It refuses to build when the web app's source carries placeholder copy (`tools/check-placeholders.sh`), and installs `web/node_modules` with `npm ci` first when it is missing. Building on Windows is fine: the tarball loses the execute bit on the Linux binaries, and `install.sh` sets it when it installs them.

The tarball also holds `MANIFEST` (version, commit, build date, processor, schema, the migrations it carries, the judge protocol, and the oldest release it upgrades from, `UPGRADES_FROM` in the `Makefile`) and `SHA256SUMS`, and `release/podium-<version>.tar.gz.sha256` sits beside it. `podium-server -version` and `podium-judge -version` print the same facts. Pushing a `v*` tag runs the same build in GitHub Actions (`.github/workflows/release.yml`) and makes a draft release with those four files; the owner reviews and publishes it. The first release, `v2.0.0` with the codename Billota (V4-27), installs fresh, so its upgrade path matters only from the release after it. The codename comes from `CODENAME` in the `Makefile` and shows beside the version on the Dashboard's Live tab.

## Deploy to the VM

The VM is Ubuntu 24.04 on **amd64 or arm64**. `make release` builds for amd64, which is what the Google Cloud VM needs (docs/OPERATIONS.md, "Google Cloud": machine, address, backups, the trial's end). `make release ARCH=arm64` builds `podium-<version>-arm64.tar.gz` for an ARM VM. On a fresh VM, in production mode (the default):

```sh
tar xzf podium-<version>.tar.gz && cd podium-<version>
sudo ./install.sh                 # every step; skips what needs a value you have not set yet
sudoedit /etc/podium/server.env   # fill in the values (docs/OPERATIONS.md, Configuration); the judge token is already set in both files
sudo ./install.sh app             # starts the server and the judge once no placeholder is left
sudoedit /etc/podium/litestream.env   # the database bucket and its key
sudo systemctl restart podium-litestream
sudoedit /etc/podium/backup.env   # heartbeat URL
sudo systemctl start podium-backup
sudoedit /etc/podium/alert.env    # the ntfy topic URL
sudo /usr/local/lib/podium/podium-alert test
sudo ./install.sh caddy           # once DNS points at the VM: the HTTPS certificate
sudo ./install.sh verify          # must end with "everything checked is in order"
```

Production needs an https `PODIUM_BASE_URL`, the Google client (its OAuth app Internal or In production, never Testing), the session secret and your own judge token; the server names anything missing and refuses to start. Then verify the sandbox on the VM itself (with the worker stopped): `sudo systemctl stop podium-judge && sudo -u judge podium-judge calibrate; sudo systemctl start podium-judge`. Keep a copy of every `/etc/podium/*.env` file in your password manager: a restore onto a new VM needs them.

Upgrades: `tools/deploy.sh <host>` from Git Bash (or `make deploy HOST=<host>`) builds the release, confirms before anything leaves the machine, and runs `sudo ./install.sh upgrade` on the VM. `sudo /usr/local/lib/podium/install.sh rollback` goes back. Do not deploy in the 48 hours before a published contest, during it, or while it is still being judged: nothing enforces this, so it is a rule in `docs/RUNBOOK.md`.

Full operations guide, configuration reference, backups, alerts, upgrades and rollback: `docs/OPERATIONS.md`. Contest day, restoring onto a new VM and the drills: `docs/RUNBOOK.md`.

## Load test

`tools/loadtest/` holds a k6 script that plays a whole contest (sign-in, event streams, drafts, standings, runs and submissions with an end-of-contest spike) against a testing-mode stack, a seed script and a summary script. How to run it: `tools/loadtest/README.md`.

## Documentation

Safe Exam Browser mode (v3.0.0): an organiser can require Safe Exam Browser for a contest; see `docs/OPERATIONS.md`.

| File | Contents |
|---|---|
| `docs/ARCHITECTURE.md` | Services, data flow, judge design, and why each choice was made |
| `docs/OPERATIONS.md` | Install, run modes, configuration variables, metrics, upgrades, backups and restore, validation troubleshooting |
| `docs/RUNBOOK.md` | Contest day: checklists, what to watch, if something goes wrong, restoring, the dry run with real students |
| `docs/AUTHORING.md` | Writing problems: the pack format, statements, subtasks, checkers, validation |
| `docs/INTEGRITY.md` | For organisers: what is recorded during a contest, what the similar-code check finds, how to record a decision about a student, and a policy template |
| `docs/API.md` | HTTP routes, the judge worker API, and their request and response shapes |
| `CHANGELOG.md` | Dated changes per release |
