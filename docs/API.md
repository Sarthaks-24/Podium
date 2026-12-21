# HTTP API

All API routes live under `/api/` and speak JSON. Every other path serves the embedded web app, which renders its own pages (see "Static files"). The judge worker has its own routes on a separate listener ("Judge worker API").

The routes are registered in `server/internal/httpapi/httpapi.go`, the judge routes in `server/internal/jobs/judgeserver`. `server/internal/httpapi/route_roles_test.go` reads every registration from the source and holds the role each route needs, so a new route without a row there fails the tests; this document lists the same routes, grouped by area. Each heading or table row names the role: public, student (anyone signed in), organiser, admin, owner (each meaning that role or above), or judge.

## Conventions

- Responses are `application/json; charset=utf-8` with `Cache-Control: no-store`.
- Request bodies are JSON sent with `Content-Type: application/json` (anything else is `415 bad_request`), at most 64 KB unless a route says otherwise, with no unknown fields and nothing after the value.
- Every response carries a strict Content-Security-Policy (`script-src 'self'`, no inline scripts), `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: same-origin` and a `Permissions-Policy` that turns off the camera, microphone and location.
- **Time.** Every time is Unix milliseconds. Answers that a page uses to show a clock carry `server_now`, and every rule about time is applied with the server's clock, never the browser's.

### Errors

Errors use one shape, with a stable machine code and a sentence for people. The web app shows `message` as it is.

```json
{ "error": { "code": "not_found", "message": "This API route does not exist." } }
```

Some errors carry more. `fields` maps a form field to what is wrong with it; `problems` lists everything wrong with an upload or a request to validate, so it can be fixed in one pass; `retry_after_s` comes with every 429; `suggested_slug` comes with a slug conflict on a restore or a pack import; `existing` comes with a pack import conflict (below).

```json
{ "error": { "code": "bad_request", "message": "Some fields need fixing.", "fields": { "title": "Enter a title of at most 120 characters." } } }
```

| Code | Status | Meaning |
|---|---|---|
| `bad_request` | 400, or 415 for a wrong content type | the request cannot be used as sent |
| `signed_out` | 401 | no session, or it has ended |
| `forbidden` | 403 | signed in, but the role is too low for the route |
| `not_allowed` | 403 | the role reaches the route, but not this person: an admin acting on an admin, an owner, `PODIUM_OWNER_EMAIL` or themself, or giving the admin or owner role |
| `not_found` | 404 | no such route, or a thing that does not exist or that the caller may not know about |
| `cross_site` | 403 | a write from another origin |
| `conflict` | 409 | the change clashes with the current state |
| `rate_limited` | 429 | too many requests; wait `retry_after_s` |
| `busy` | 429 | the one slot for this kind of request is taken; also carries `Retry-After` and `retry_after_s` |
| `internal` | 500 | the server failed; the cause is in its log |
| `testing_mode_local` | 403 | testing mode, and the request did not come from this machine |

Areas add their own codes, listed with their routes: `disabled` (sign-in), `bad_pack`, `not_ready`, `too_large` (problems), `no_key`, `no_model`, `bad_key`, `provider_error` (AI wizard), `not_started`, `contest_over`, `too_early`, `contest_ended`, `not_participant`, `ai_unconfirmed` (contests), `stream_limit`, `unsupported` (event stream), `contest_live`, `already_running` (similar code), and `unauthorized`, `protocol`, `lease`, `bad_report`, `bad_upload` (judge).

### Sign-in, roles and requests

- **Sessions.** Signing in sets an HttpOnly session cookie, `SameSite=Lax`, with no `Expires` or `Max-Age`, so the browser forgets it when it closes, which matters on shared lab PCs. The server ends every session 12 hours after sign-in however much it is used (sessions never renew), at sign-out, when an owner ends the person's sessions or disables the account, and when the server starts in a different `PODIUM_MODE` than last time. With an `https` base URL the cookie is `__Host-podium_session` and marked `Secure`; with a local `http` base URL it is `podium_session`.
- **Roles.** `student` < `organiser` < `admin` < `owner`. An admin organises like an organiser and also manages students and organisers (below, "Settings"). Before v1.3 the organiser role was stored as `admin` (migration `0002_v4_roles` renamed it); site audit rows written before that migration are read with `organiser` in place of `admin`. A route needs its role or a higher one: without a session it answers `401 signed_out`, below the role `403 forbidden`. Roles are read from the database on every request, so removing an organiser takes effect at once.
- **Cross-site requests.** `POST`, `PUT`, `PATCH` and `DELETE` under `/api/` are refused with `403 cross_site` unless the request's `Origin` matches `PODIUM_BASE_URL` (or, without an `Origin` header, `Sec-Fetch-Site` is `same-origin` or absent).
- **Testing mode is local only.** With `PODIUM_MODE=testing`, a request whose `Host` is not `localhost`, `127.0.0.1` or `[::1]` (any port), or that carries `X-Forwarded-For`, `Forwarded`, `X-Real-IP` or `X-Forwarded-Host`, is refused with `403 testing_mode_local`: a proxy in front means the browser is not on this machine.

### Limits

| Limit | Value | Answer |
|---|---|---|
| Requests open at once per session cookie | 8 (the event stream is not counted) | `429 rate_limited`, `Retry-After: 1` |
| Heavy reads per user: the contest list, a contest, a contest problem, the standings, the organiser's problem workspace, account lookup and the similar-code reads | 10 a second on average, bursts of 20 | `429 rate_limited` with the wait |
| Before sign-in, per client address | see "Before sign-in" | `429 rate_limited`, or a redirect for the Google routes |
| Upload bodies (a pack, a test zip) | 120 s to arrive; every other body must arrive within the server's 15 s read timeout | the connection is closed |

## Health and metrics

### `GET /healthz` (public)

| Status | Body |
|---|---|
| 200 | `{"status":"ok","db":"ok"}` |
| 503 | `{"status":"degraded","db":"unreachable"}` |

A request from the VM itself (a loopback peer with no forwarding headers) also gets the release and the judge queue, for `install.sh verify` and `podium-check`: `{"status":"ok","db":"ok","version":"v2.0.0","schema":"0001_v3","jobs_queued":2,"oldest_queued_s":40,"judge_last_claim_s":1}`. `judge_last_claim_s` is `null` when no judge has asked for work since the server started. Through Caddy the answer never carries these, so a scanner cannot match the version against known bugs.

### `GET /api/admin/metrics` (organiser)

What an organiser watches on contest day; also read by the load test (`tools/loadtest`). Cheap enough to poll every few seconds: two indexed queries and in-memory counters.

```json
{ "server_now": 1792183192400, "uptime_s": 5400, "version": "v2.0.0",
  "queue": { "kinds": { "submit": { "queued": 40, "leased": 2, "finished_last_minute": 31, "finished_last_5_min": 150 },
                        "run": { "queued": 3, "leased": 0, "finished_last_minute": 12, "finished_last_5_min": 55 } },
             "queued": 43, "leased": 2, "queued_paused": 0, "oldest_queued_s": 81.5,
             "leased_jobs": [ { "id": 9120, "kind": "submit", "worker": "vm-1", "attempts": 1, "running_s": 2.4 } ],
             "submit_wait_p50_ms": 30500, "submit_wait_p95_ms": 78000, "submit_total_p50_ms": 33800, "submit_total_p95_ms": 84100,
             "submits_judged_last_10_min": 290, "failed_last_5_min": 0 },
  "events": { "connections": 712, "users": 698 },
  "db": { "max_open": 8, "open": 8, "in_use": 1, "idle": 7, "waits": 120, "wait_ms": 340 },
  "process": { "goroutines": 1480, "heap_mb": 41, "sys_mb": 78, "gc_cycles": 902 } }
```

- `queue.kinds` lists every job kind, with zeros when idle. `queued` includes jobs held back by a paused contest (`queued_paused`).
- `finished_*`, the `submit_*` percentiles (Submit to first claim, and Submit to verdict, over submissions closed in the last 10 minutes) and `failed_last_5_min` live in memory and restart at zero with the server.
- `db.waits` and `db.wait_ms` count, since the start, requests that waited for a database connection.

### `GET /api/admin/live` (admin)

The Dashboard's Live tab (V4-17): what an admin watches during a run. From memory and two stat calls, so the tab reads it every 5 s while it is open.

```json
{ "server_now": 1792183192400, "release": "v2.0.0 Billota", "signed_in_now": 42, "judge_last_seen_s": 3, "queued": 2, "submit_wait_p50_ms": 2400,
  "disk_free_mb": 18432, "database_mb": 54, "last_backup_at": 1792120000000 }
```

- `release` is the running version and its codename (`dev` on a plain build). Only admins see it; `/healthz` hides the version from the public.
- `signed_in_now` counts people with a page open (an event stream), not every valid session.
- `judge_last_seen_s` is how long ago a judge last asked for work; `null` when none has since the server started.
- `disk_free_mb` is the space left where the database lives, `-1` when the server cannot tell (any system but Linux); `database_mb` is the database file and its write-ahead log.
- `last_backup_at` is the time of the newest nightly backup, read from the `latest` link `podium-backup` keeps in `PODIUM_BACKUP_DIR`; `null` when there is none.

## Sign-in and the signed-in person

### `GET /api/auth/config` (public)

What the sign-in page, the footer and the privacy page need before anyone signs in. No contest data, no counts, no version number: only the release's codename, which the footer shows.

```json
{ "contact_email": "podium@college.edu",
  "mode": "production",
  "signin_open": true,
  "organisation": { "name": "Example College of Engineering", "contact_email": "podium@college.edu",
                    "phone": "+91 80 1234 5678", "privacy_contact": "privacy@college.edu" },
  "retention": [
    { "id": "sessions", "data": "Sign-in sessions", "amount": 12, "unit": "hours", "after": "sign_in", "kept": "12 hours after sign-in" } ],
  "codename": "Billota" }
```

| Field | Meaning |
|---|---|
| `contact_email` | the site contact, shown in the footer ("Problems with the site? Email ...") and on sign-in: `organisation.contact_email`, or `""` until an owner enters one (pages then leave the contact line out). Each contest has its own `contact_email` on its page. `PODIUM_OWNER_EMAIL` is never shown here: that account is often the developer's |
| `mode` | `testing`, `dev` or `production`. In `testing` the web app shows the test sign-in form and the testing-mode banner instead of "Continue with Google" |
| `signin_open` | `false` while an owner or an admin has closed sign-in (V4-17); the sign-in page then says so |
| `organisation` | the site settings an owner enters under Settings, Organisation: `name`, `contact_email`, `phone`, `privacy_contact`, each `""` until entered; a page shows nothing for an empty field |
| `codename` | the release's codename (`CODENAME` in the `Makefile`), `""` on a plain build. The footer shows it as "podium Billota". The version number is never public (V4-27) |
| `retention` | every retention period the server applies, in the order the privacy page lists them, from `server/internal/retention/periods.go`. The privacy page renders its table from this list |

A `retention` row is `{id, data, amount, unit, after, kept}`. The ids are `sessions` (12 hours after sign-in), `integrity_events` (180 days after the contest), `run_payloads` (30 days after the run) and `backups` (14 days); `unit` is `hours`, `days` or `years`; `after` is `sign_in`, `created` or `contest_end`; `kept` is the period as one phrase. The table with its reasons is in `docs/OPERATIONS.md`, "Retention".

### `POST /api/auth/test-signin` (public, testing mode only)

Registered only when `PODIUM_MODE=testing`, which serves loopback alone; in other modes the path is `404 not_found`. Signs in as anyone with any role, without Google. The request must also carry an `Origin` equal to the base URL.

Request: `{"email":"asha@college.edu","name":"Asha Rao","role":"organiser","next":"/admin/problems"}`. `name` and `next` may be empty; `role` is `student`, `organiser`, `admin` or `owner`. The account is created if needed, otherwise its name and role are updated; an account already linked to a Google account keeps its stored role, so nothing chosen here outlives testing mode. `PODIUM_OWNER_EMAIL` always keeps the owner role.

| Status | Body |
|---|---|
| 200 | `{"next":"/admin/problems"}` with the session cookie set; anything in `next` that is not a path on this site becomes `/` |
| 400 `bad_request` | not an email address, or an unknown role |
| 403 | `cross_site` (no `Origin`, or not the base URL), `testing_mode_local`, or `disabled` (an owner disabled the account) |

Any session the browser already had ends. Nothing made here survives a change of mode: when the server next starts in `dev` or `production`, every session ends and every organiser, admin or owner without a linked Google account (other than `PODIUM_OWNER_EMAIL`) becomes a student again.

### `GET /api/auth/google/start` (public, browser navigation)

Not registered in testing mode, nor is the callback. `?next=/path` is where to land afterwards; it must be a path on this site (starts with `/`, not `//`), else `/`.

Redirects (302) to Google's consent screen with PKCE, a nonce and a state value held in a short-lived signed cookie. It shows the account chooser and asks for a sign-in from the last 5 minutes (`prompt=select_account`, `max_age=300`), so on a shared PC the previous student's Google session is not one click away.

### `GET /api/auth/google/callback` (public, Google redirects here)

Verifies the state, exchanges the code, verifies the ID token (signature, issuer, audience and authorised party, expiry, nonce, and `auth_time` no older than 5 minutes when present) and requires `email_verified`. An email may sign in only when it is on the list of people (every account is one row of it, V4-15) and the account is not disabled; `PODIUM_OWNER_EMAIL` is always on it, because the server puts it back at every start. Addresses are compared trimmed and in lower case, and for `gmail.com` and `googlemail.com` without the dots of the local part (Gmail ignores them); nothing else is rewritten. A refused address is recorded (address, first and last time, count; the 500 most recent are kept) so People can let it in. Each account is bound to the Google account (`sub`) that first signed in with it; a different Google account with the same address is refused. On success it updates the listed account (name and picture from Google; the address stays as it was listed), ends any session the browser had, starts a new one and redirects to `next`.

On failure it redirects to `/signin?error=<code>`:

| Code | Meaning |
|---|---|
| `closed` | sign-in is closed (Dashboard, Sign-in tab) and the person is below admin; sessions already open keep working |
| `not_listed` | the email is not on the list of people; the page says "Your email is not on the list for this site. Ask the organiser to add it." (a v1.2 `domain` link reads the same) |
| `unverified` | Google has not verified the address |
| `disabled` | an owner disabled the account |
| `banned` | a site ban; the sign-in page also gets `until`, the end as Unix ms, or `0` for a ban with no end. The reason is never sent |
| `account` | the address is linked to a different Google account (an owner can reset the link) |
| `expired` | the attempt took too long, was started in another tab, or was already finished once |
| `google` | Google refused, or the person cancelled, or the answer could not be verified |
| `server` | the server failed while recording the sign-in |
| `rate_limited` | too many Google sign-in exchanges in flight at once; wait a few seconds |

### Before sign-in: the per-address limit

The routes a visitor reaches without a session have budgets per client address, each a token bucket:

| Routes | Burst | Refill |
|---|---|---|
| `GET /healthz`, `GET /api/auth/config`, `POST /api/auth/logout` | 2,500 | 50 a second |
| `POST /api/auth/test-signin` | 2,000 | 20 a second |
| session cookies the database does not know | 1,000 | 10 a second |

`GET /api/auth/google/start` has no per-address bucket (it only seals a cookie and redirects to Google), so one client behind campus NAT cannot block sign-in for everyone. On `GET /api/auth/google/callback`, the server verifies the sealed flow cookie, state and single-use flow first and then caps concurrent outbound token exchanges to Google at 20 globally (`Retry-After: 2`, redirecting to `/signin?error=rate_limited`). Past a per-address budget, JSON routes answer `429 rate_limited` with `Retry-After`. The address is the peer's, or behind Caddy the last `X-Forwarded-For` entry; IPv6 addresses share a budget per /64. Requests from the VM itself are not counted. A session the server issued or accepted in the last minute skips the unknown-cookie budget, so a flood of forged cookies from a campus NAT cannot lock out the real students behind it.

Each sign-in attempt can be finished once: the callback remembers the state of every attempt until it expires (10 minutes), and a second callback with the same state gets `/signin?error=expired` without calling Google.

### `POST /api/auth/logout` (public)

Ends the current session on the server (the row is deleted, so a copied cookie is useless), forgets the session's AI keys and clears the cookie. `204`, also when already signed out.

### `GET /api/me` (student)

`200 {"id":1,"email":"a@college.edu","name":"Asha Rao","avatar_url":"https://...","role":"student","theme":"","verdicts":"standard","editor_colours":"night","theme_custom":null}`. `theme` is a display theme id (a built-in theme, a preset, or `custom`), or `""` to follow the system; `verdicts` is `standard` or `signal` (colour-blind safe verdict colours); `editor_colours` is one of `night`, `paper`, `midnight`, `dusk`, `high-contrast`; `theme_custom` is `null` or the custom theme's three inputs, `{"background":"#1a2b3c","accent":"#e07a5f","contrast":"standard"}`. The server stores the inputs and never derives a colour: the web app does (`lib/theme-engine.ts`).

### `GET /api/me/profile` (student)

The signed-in person's own dates for the `/me` page (v1.3): `200 {"member_since":1789000000000,"last_sign_in":1792180000000}`, Unix milliseconds; `last_sign_in` is `0` for an account that never signed in. Nobody can ask for anyone else's.

### `GET /api/me/contests` (student)

The contests the signed-in person entered (a start, or a submission that counts), newest first, archived ones left out, for the `/me` page (v1.3): `200 {"contests":[{"slug","title","starts_at","state","score","max_score","place","of"}],"server_now"}`. `score` is their own total, always shown, as on the contest page. `place` and `of` (their rank and the number of rows on the board) come from the board students see now and are left out while it is frozen (during the freeze, and after the end while the organisers hold the reveal), and for anyone the board leaves out. No other person's data is ever in it.

Each row also carries `to_finish` and `editorial` (v2.0.2). `to_finish` is `[{"label","title","score","max","can_practice"}]`: once every window of the contest is over (the close plus the longest personal extension) and the person may still open it, the problems where neither their contest score nor their best practice score reaches `max` (never-tried ones included, deleted ones left out). `title` is the pinned title and `score` the better of the two scores. `can_practice` is true when the contest allows practice after the end and the problem is ready; when practice is open but the problem changed after the contest, it is false and the workspace refuses with `409 practice_changed`. It is `[]` for live, frozen and upcoming contests, before the last window closes, and after an invite is withdrawn. `editorial` is true when the editorial is published and every window is over. A client that ignores both fields behaves as before.

### `PUT /api/me/preferences` (student)

Saves the display preferences, so they follow the account to another machine. Request: `{"theme":"dark","verdicts":"signal","editor_colours":"dusk","theme_custom":{"background":"#1a2b3c","accent":"#e07a5f","contrast":"high"}}`.

| Field | Rule |
|---|---|
| `theme` | required. `""` or 1 to 32 characters of `a-z`, `0-9` and `-`; the server checks only the shape, and the web app treats an id it does not know as `""`. `custom` needs a custom theme in the request or already saved |
| `verdicts` | required. `standard` or `signal` |
| `editor_colours` | optional. One of `night`, `paper`, `midnight`, `dusk`, `high-contrast`. Left out, the saved value is kept |
| `theme_custom` | optional. An object with exactly `background` and `accent` (each `#RRGGBB`, either case, stored lowercase) and `contrast` (`standard` or `high`). Left out, the saved value is kept; `null` clears it |

Response `200`: the request as sent. Errors: `400 bad_request` with `error.fields` naming each bad field (`theme`, `verdicts`, `editor_colours`, `theme_custom`), for example `{"error":{"code":"bad_request","message":"...","fields":{"editor_colours":"Choose an editor colour scheme from the list."}}}`. An extra key, a short colour, a colour name or an unknown contrast word in `theme_custom` is refused the same way.

## Settings: people, sign-in and organisation

The routes behind the Settings page. Reading people, giving and removing roles, ending sessions, disabling, enabling and reading the site audit need the admin role; resetting a Google link and the site settings need the owner role; the account lookup needs the organiser role.

An admin acts only on students and organisers, and gives only the organiser role: acting on an admin, an owner, `PODIUM_OWNER_EMAIL` or themself, or giving the admin or owner role, is `403 not_allowed` with a sentence that says an owner must do it (`not_allowed`, not `forbidden`, so a page can tell a refused change from a lost role). The check runs inside the change itself (`server/internal/auth/rules.go`), so every route that changes an account applies it. Every change here (roles, domains, disabling and enabling, ended sessions, Google link resets, site settings) writes a site audit row in the same transaction as the change.

`Account` is `{id, email, name, role, disabled, last_login_at}`; `last_login_at` is `null` for someone added who never signed in.

| Route | Request | Success | Errors |
|---|---|---|---|
| `GET /api/admin/people` | | 200 `{people, list, counts, refused, disabled, organisation}` (below) | |
| `GET /api/admin/people/{id}/submissions` | `?page=1` (50 per page) | 200 `{submissions:[{id, contest_id, contest_title, problem_label, problem_id, created_at, state, verdict, score, max_score}], page, has_more, server_now}`; admin and owner only |
| `POST /api/admin/people/{id}/export` | `{"sections":["profile","contests","bans","drafts","questions","submissions","battles","integrity"],"format":"json"\|"zip","reason":"..."}` (reason 10 to 500 characters); owner always, admin when `export_roles` is `owner_admin` | 200 file attachment (`podium-data-<user id>-<yyyy-mm-dd>.json` or `.zip`); records site audit `personal_data_exported` only after the file builds | `400 bad_request` with `fields`, `403 export_not_allowed`, `404 not_found`, `409 export_busy`, `413 export_too_large` |
| `POST /api/admin/people` | `{"email":"ta@college.edu","role":"organiser"}`; `role` is `organiser`, `admin` or `owner`; the person need not have signed in, and the role is theirs at first sign-in | 200 the person, as in `people` | `400 bad_request` (email or role), `403 not_allowed` (an admin out of bounds), `409 conflict` (the configured owner, or the change would leave no owner) |
| `DELETE /api/admin/people/{id}` | | 204: the person becomes a student and their sessions end | `404 not_found`, `403 not_allowed` (an admin out of bounds), `409 conflict` (the configured owner, or the last owner) |
| `POST /api/admin/accounts/reset-google` | `{"email":"asha@college.edu"}` | 204: unlinks the Google account and ends their sessions; the next Google account to sign in with the address is linked | `404 not_found` |
| `POST /api/admin/accounts/end-sessions` | `{"email"}` | 200 `{"account": Account, "ended": 2}`: signs the person out everywhere; their open event streams close at the next clock tick (25 s at most) | `404 not_found`; `403 not_allowed` (an admin out of bounds) |
| `POST /api/admin/accounts/disable` | `{"email"}` | 200 `{"account": Account, "ended": 1}`: ends every session; the account is refused at sign-in and at every signed-in route | `404 not_found`; `403 not_allowed` (an admin out of bounds); `409 conflict` for `PODIUM_OWNER_EMAIL` and for disabling yourself |
| `POST /api/admin/accounts/enable` | `{"email"}` | 200 `{"account": Account, "ended": 0}`: they may sign in again | `404 not_found`; `403 not_allowed` (an admin out of bounds) |
| `GET /api/admin/accounts` (organiser) | `?email=` | 200 `{"account": Account, "server_now"}` | `400 bad_request` without an email; `404 not_found` "Nobody with that email has an account."; anyone below organiser gets the same `403` whether or not the address exists |
| `POST /api/admin/people/import` | `{"text":"a@college.edu, b@college.edu","dry_run":true}`: addresses separated by commas, semicolons, spaces or new lines, at most 500 | 200 `{added, duplicates, invalid}`, each a list of addresses; with `dry_run` nothing is saved, so the page shows the counts first; the second call saves the same answer. Added people are students. A duplicate is an address already on the list or earlier in the paste (compared as sign-in compares) | `400 bad_request` (more than 500) |
| `POST /api/admin/people/remove` | `{"email"}` | 200 `{"deleted": true}` for someone who never signed in (the row goes); `{"deleted": false}` for someone who did: the account is disabled and every session ends, because their submissions point at it | `404 not_found`, `403 not_allowed` (an admin out of bounds), `409 conflict` (`PODIUM_OWNER_EMAIL`, yourself, the last owner) |
| `PUT /api/admin/signin` | `{"open": false}` | 200 `{"open": false}`: closes (or opens) sign-in for everyone below admin; setting what it already is changes nothing | `400 bad_request` without `open` |
| `POST /api/admin/people/let-in` | `{"email"}` | 204: the address is on the list as a student (if it was not) and its refused row is gone | `400 bad_request`, `403 not_allowed` |
| `PUT /api/admin/site-settings` | `Organisation`, every contact field present (`""` clears one), plus optional `export_roles` (`"owner"` or `"owner_admin"`, defaults to current value or `"owner"`) | 200 the saved `Organisation` | `400 bad_request` with `fields` |
| `GET /api/admin/site-audit` | `?page=&action=&q=&since=&until=` | 200 `{entries, page, has_more, server_now}` (below) | |

`GET /api/admin/people` answers (with `signin_open` beside the fields below):

```json
{ "people": [ { "id": 1, "email": "owner@college.edu", "name": "Priya Raman", "role": "owner",
                "last_login_at": 1792183192359, "locked": true, "disabled": false } ],
  "list": [ { "id": 1, "email": "owner@college.edu", "name": "Priya Raman", "role": "owner",
              "last_login_at": 1792183192359, "disabled": false, "locked": true },
            { "id": 9, "email": "ravi@college.edu", "name": "", "role": "student",
              "last_login_at": null, "disabled": false, "locked": false } ],
  "counts": { "on_list": 2, "signed_in": 1, "never_came": 1 },
  "refused": [ { "email": "stranger@example.org", "count": 2, "first_at": 1792183000000, "last_at": 1792183100000 } ],
  "disabled": [ { "id": 7, "email": "asha@college.edu", "name": "Asha Rao", "role": "student",
                  "disabled": true, "last_login_at": 1792183100000 } ],
  "organisation": { "name": "", "contact_email": "", "phone": "", "privacy_contact": "", "export_roles": "owner" } }
```

`people` is everyone with the organiser, admin or owner role, owners first, then admins. `list` is everyone on the sign-in list, students included, by role then name; `counts` leaves disabled accounts out. `refused` is the refused addresses, newest first. `locked` is true for `PODIUM_OWNER_EMAIL`, whose owner role comes from the server configuration. `disabled` lists every disabled account, by email. The account lookup matches the address as sign-in stores it (trimmed, lower case) and never logs it.

`Organisation` (the screen calls its email "Site contact email"), shown in the footer, on the sign-in page and on the privacy page, stored in the server's `settings` table and never in an environment variable:

| Field | Rule |
|---|---|
| `name` | at most 120 characters, one line |
| `contact_email` | the site contact: an email address, at most 254 characters; shown as a `mailto:` link. The JSON name is unchanged from earlier builds |
| `phone` | at most 32 characters of digits, spaces, `+`, `-`, `(`, `)` and `.`, with at least 6 digits; shown as a `tel:` link |
| `privacy_contact` | who to ask about personal data: a name or an address, at most 200 characters, one line |
| `export_roles` | who may export personal data: `owner` (default) or `owner_admin`. Returned to signed-in admins and owners only, never on unauthenticated `/api/auth/config` |

Leading and trailing spaces are trimmed. A change writes one `settings_changed` audit row naming the fields that changed, never the values.

### The site audit

Every change to people, the sign-in list and the site, newest first, 100 per page. It is the Dashboard's Audit tab; owners and admins read it (admin role).

```json
{ "entries": [ { "id": 31, "at": 1792311120000, "action": "role_granted",
                 "actor": { "user_id": 1, "email": "owner@college.edu", "role": "owner" },
                 "subject_email": "ta@college.edu", "details": { "role": "organiser", "from_role": "student" } } ],
  "page": 1, "has_more": false, "server_now": 1792311200000 }
```

- Filters: `action` keeps one action; `q` keeps rows whose actor or subject email contains the text (any case); `since` and `until` are Unix ms (inclusive, exclusive).
- `actor` is `null` for a change the server made itself (a change of run mode). The actor's email and role are as they were at the time.
- The table is append only: database triggers refuse every update and delete. It never holds an AI key, a session token, a cookie or an OAuth code; a test writes fake ones through every audited path and searches the table for them.

| `action` | `subject_email` | `details` |
|---|---|---|
| `role_granted` | the person | `{role, from_role}` |
| `role_revoked` | the person | `{from_role, sessions_ended}` |
| `person_added` | the person | `{}` |
| `list_imported` | `""` | `{added, duplicates, invalid}` (counts) |
| `person_removed` | the person | `{deleted, sessions_ended}` |
| `let_in` | the person | `{}` |
| `signin_closed`, `signin_opened` | `""` | `{}` |
| `domain_added`, `domain_removed` | `""` | `{domain}`, `{domain, sessions_ended}`: only in rows from before v1.3 |
| `account_disabled` | the person | `{sessions_ended}` |
| `account_enabled` | the person | `{}` |
| `sessions_ended` | the person | `{count}` |
| `google_reset` | the person | `{sessions_ended}` |
| `problem_deleted` | `""` | `{problem_id, slug, used, contests}`: the original slug and the number of contests that held the problem; never any problem text |
| `mode_changed` | `""` | `{from, to, sessions_ended, demoted, disabled}`: the server started in another run mode; `disabled` counts the accounts that signed in only through testing mode (V4-15) |
| `settings_changed` | `""` | `{fields}`: the names of the site settings that changed |
| `user_forgotten` | `""` | `{user_id, placeholder, role}` and a count per thing erased: `podium-server forget-user`; the person is named by id only |
| `problem_accepted` | `""` | `{problem_id, slug, content_hash, reason}`: validated AI draft accepted without review |
| `problem_acceptance_withdrawn` | `""` | `{problem_id, slug, reason}`: acceptance withdrawn by staff or automatically on `content changed` |
| `problem_tags_removed` | `""` | `{tag, count, problem_ids}`: bulk tag removal |
| `ban_made` | the banned person | `{ban_id, scope, contest_id, until, reason}` |
| `ban_lifted` | the banned person | `{ban_id, scope, contest_id, reason}` |
| `personal_data_exported` | the subject | `{sections, format, reason, bytes}`: written only after a completed export |

Show an unknown action by its name.

## Problems (organiser)

Every route here needs the organiser role, except the three delete routes (`delete`, `delete-info` and the Deleted list) and the acceptance routes, which need admin. The pack format and the rules for tests, subtasks, checkers and generators are in `docs/AUTHORING.md`. An `{id}` that is not a problem is `404 not_found` on every route.

| Route | Request | Success |
|---|---|---|
| `GET /api/admin/problems` | `?archived=1` to include archived problems | 200 `{"problems":[ProblemSummary]}`, most recently changed first |
| `POST /api/admin/problems/tags/remove` | `{"ids":[1,2,3],"tag":"math"}`; 1 to 500 ids | 200 `{"changed":[1,2]}`; 400 for invalid ids or an empty tag; 422 `ai_draft_tag` when the tag is the AI draft marker |
| `POST /api/admin/problems/accept` | `{"ids":[1,2,3],"reason":"Reviewed generated problems"}`; 1 to 500 ids | 200 `{"accepted":[1,2],"refused":[{"id":3,"code":"not_ai"}]}`; 422 `reason`; 403 |
| `POST /api/admin/problems/{id}/accept/withdraw` | `{"reason":"No longer approved"}` | 204; 409 `not_accepted`; 422 `reason`; 403 |
| `POST /api/admin/problems` | `{"title":"Two sum","client_key"}` | 201 `Problem` with a starter statement and C++ reference; the slug is made from the title (`two-sum`, then `two-sum-2` when taken). A repeated `client_key` (v1.3) answers 201 with the problem the first request made |
| `POST /api/admin/problems/import` | the pack as a zip body, at most 32 MB; optional query `on_conflict` (`rename`, `archive_existing` or `replace`), `slug` (the new slug, for `rename`) and `file_name` (the pack's file name, for the note of a `replace`) | 201 `Problem`; `warnings` names files in the pack podium ignores. Without `on_conflict`, a slug that is taken is a 409 (below). `rename` imports a new problem under `slug` (400 `fields.slug` when it breaks the slug rule, 409 when it is taken too). `archive_existing` archives the problem that has the pack's slug and imports the pack under it, in one transaction. `replace` saves the pack as one new revision of that problem, keeping its id, slug, author and submissions; the revision note is "Replaced from pack `<file_name>`", and origin and tags come from the pack as on a fresh import. When nothing holds the slug any more, both act as a plain import. An unknown `on_conflict` is 400 `fields.on_conflict` |
| `GET /api/admin/problems/{id}` | | 200 `Problem` |
| `PUT /api/admin/problems/{id}` | `ProblemEdit`, at most 512 KB | 200 `Problem` |
| `DELETE /api/admin/problems/{id}` | | 204: archives the problem, kept with its tests. Its slug is freed: `slug` becomes `<slug>-archived-<id>` and the original moves to `archived_slug`, so a new problem can use it. Archiving an archived problem changes nothing |
| `POST /api/admin/problems/{id}/restore` | `{"slug":""}` (the body may be left out) | 200 `Problem`, no longer archived. An empty `slug` gives the original slug back; a given `slug` must follow the slug rule. Restoring a problem that is not archived changes nothing. 409 `conflict` when the slug is used by another problem, with `fields.slug`, `suggested_slug` (a free slug built from it) and the message "Another problem now uses two-sum. Choose a new slug." The restore is logged as `problem restored` |
| `GET /api/admin/problems/deleted` | | 200 `{"problems":[{id, slug, title, deleted_at, deleted_by, used}]}`, most recently deleted first. `slug` is the original slug, `deleted_by` the email of the person (`""` when that account is gone), `used` whether a contest held the problem or anyone submitted or ran code. Admin and owner only |
| `GET /api/admin/problems/{id}/delete-info` | | 200 `{used, contests, unended, practice}`, each list `[{contest_id, slug, title, label}]`: every contest that holds the problem, those that have not ended (they block a delete) and the ended published contests with practice on, where practice for it closes. Admin and owner only; the Delete dialog reads it |
| `POST /api/admin/problems/{id}/delete` | no body | 204: the problem becomes a tombstone (below). Admin and owner only; the service decides which of the two may delete which problem. 403 `not_allowed`, 409 `in_unended_contest` and 409 `deleted` are in the errors table. Logged as `problem deleted`, and written to the site audit as `problem_deleted` |
| `PUT /api/admin/problems/{id}/tests` | a zip of `NN.in` files, each with an optional `NN.out`; `?reason=` as for a save | 200 `Problem` |
| `GET /api/admin/problems/{id}/tests/{idx}/{part}` | `{part}` is `input` or `output` | 200 the file, `text/plain`, as an attachment `test-NN.in` or `test-NN.out`; 404 for an output not made yet |
| `GET /api/admin/problems/{id}/export` | | 200 the pack, `application/zip`, as `<slug>.zip` (format 1; for an archived problem the slug is `archived_slug`, in the file name and in `problem.yaml`, so a re-import gets it back); outputs not made yet are left out |
| `POST /api/admin/problems/{id}/validate` | no body | 202 `Validation` |
| `GET /api/admin/problems/{id}/validation` | | 200 the latest `Validation`; 404 when never validated |
| `POST /api/admin/problems/{id}/generate` | `{"all":false}`, `{"all":true}` or `{"then_validate":true}` | 202 `Generation` |
| `GET /api/admin/problems/{id}/generation` | | 200 the latest `Generation`; 404 when never run |
| `POST /api/admin/problems/{id}/generate-inputs` | no body | 202 `InputGeneration` |
| `GET /api/admin/problems/{id}/input-generation` | | 200 the latest `InputGeneration`; 404 when never run |

### Pack import conflict

When the pack's slug is already a problem's and no `on_conflict` is given, the import answers 409 `conflict`:

```json
{ "error": {
    "code": "conflict",
    "message": "A problem with the slug two-sum already exists. Choose what to do with this pack.",
    "suggested_slug": "two-sum-2",
    "existing": {
      "id": 12, "title": "Two sum", "slug": "two-sum",
      "live_contests": [], "hidden_live_contests": 0,
      "open_contests": [{ "contest_id": 4, "slug": "week-3-practice", "title": "Week 3 practice", "label": "A" }],
      "hidden_open_contests": 2 } } }
```

`live_contests` are the running contests that pin the problem and `open_contests` the other published contests that have not ended, each listed only when the caller manages it; the rest are counted in `hidden_live_contests` and `hidden_open_contests`. `replace` while `live_contests` or `hidden_live_contests` is not empty answers 409 with code `problem_live`, the same `existing` and a message such as "Two sum is in Week 3 practice, which is running. Edit it from the problem page, where you can update students." Replacing an archived problem is 400 `fields.on_conflict`.

### Shapes

`ProblemSummary`:

```json
{ "id": 3, "slug": "a-plus-b", "title": "A plus B", "difficulty": "easy", "tags": ["math"],
  "origin": "import", "archived": false, "battle_allowed": false, "battle_topics": [],
  "archived_slug": "", "test_count": 6, "points": 100,
  "validated": true, "validated_at": 1792183192359, "updated_at": 1792183100000,
  "shown_in_practice": false, "accepted": false }
```

`accepted` appears in staff responses and is true only while an acceptance matches the problem's current content hash.

- `archived_slug` is the slug an archived problem had before archiving freed it; `""` for a problem that is not archived, and for one archived before v2.0.1 whose freed slug was already taken (its slug never moved).
- `difficulty` is `easy`, `medium`, `hard` or `""`. `origin` is `manual`, `import` or `ai` (the AI wizard). A wizard draft carries the tag `ai draft` until a person changes its statement, reference or brute force.
- `validated` is true when the last passing validation covers the problem as it is now (its content hash equals the problem's); `validated_at` is `null` otherwise.
- `battle_allowed` and `battle_topics` (v2.2.0) are the "Allowed in battles" flag and the topic ids tagged on the problem, `[]` when none (see "Battles: problem flag and pool"). Both are outside `content_hash` and every revision. They are on `ProblemSummary`, so the bank list and `Problem` carry them.
- `shown_in_practice` is true when a published contest that pins the problem has shown students its first failing hidden test in practice after its end. Such a contest keeps the problem (`PUT .../problems` refuses to drop it), so the mark stays.

`Problem` is `ProblemSummary` plus:

```json
{ "statement_md": "Read two integers...", "time_limit_ms": 1000, "memory_limit_mb": 256,
  "checker": "tokens", "epsilon": 1e-6, "checker_source": "",
  "reference": { "language": "cpp17", "source": "#include <cstdio>..." },
  "brute": { "language": "python3", "source": "..." }, "validator": null,
  "generator": { "language": "python3", "source": "import random, sys..." },
  "plan": [ { "idx": 3, "subtask": 1, "seed": 3, "args": ["n=10"] } ],
  "samples": [1, 2],
  "subtasks": [ { "idx": 1, "points": 40, "title": "Small numbers", "tests": "3-4", "generator_args": ["n=10"] } ],
  "tests": [ { "idx": 1, "sample": true, "subtask_idx": null, "input_size": 8, "output_size": 3,
               "input_preview": "2\n1 2\n", "output_preview": "3\n", "output_missing": false } ],
  "starters": { "python3": "import sys\n..." },
  "mode": "whole", "locked_top": {}, "locked_bottom": {},
  "content_hash": "9f2c...", "validated_hash": "9f2c...",
  "revision": { "id": 14, "rev": 3 }, "live_contests": [ { "contest_id": 4, "slug": "week-6", "title": "Week 6", "label": "B" } ],
  "open_contests": [ { "contest_id": 5, "slug": "week-7", "title": "Week 7", "label": "A" } ], "hidden_open_contests": 0,
  "problems": [], "warnings": ["No input validator: validation cannot check inputs against the constraints."] }
```

- `language` is `cpp17`, `java21`, `python3` or `node22`. `brute`, `validator` and `generator` are `null` when absent.
- There are two kinds of test: examples (`samples`, shown to students) and hidden tests, each in a subtask. The editor shows each test's role as Example, Subtask N or Not in a subtask, and saves the same `samples` and `subtasks[].tests` lists.
- `plan` lists the tests the generator makes: test `idx` of subtask `subtask`, made by running the generator with argv `seed` followed by `args`. `subtasks[].generator_args` are the arguments proposed for new planned tests of that subtask.
- `checker` is `tokens`, `exact`, `float` or `custom`. `epsilon` matters only for `float`; `checker_source` is the testlib checker for `custom`, `""` otherwise.
- `tests[].subtask_idx` is `null` for an example. Previews are the first 200 bytes, cut at a whole UTF-8 character. `output_missing` is true while a test has no expected output; Validate makes it first.
- `revision` is the problem's newest revision. `live_contests` are the published contests that pin the problem and are running now; while there are any, a save needs a `reason`. `open_contests` are the published contests that pin the problem and have not ended, started or not, limited to those the caller manages; `hidden_open_contests` counts the others. The archive dialog lists them: an archived problem keeps working in a contest, but cannot be updated there until restored.
- `problems` lists what stops validation and judging (a test in no subtask, a range naming a missing test, a test with no expected output); `warnings` is advice that does not (points not adding up to 100, no brute force, no validator, more than 10 hidden tests).
- `mode` (v2.0.2) is `whole` (the student writes the whole program) or `function` (the student writes only a function). For a function problem, `locked_top` and `locked_bottom` hold the locked code before and after the student's, by language, and `starters` holds each language's stub; the languages with a locked bottom are the ones the problem offers. Both are `{}` for a whole problem. See `docs/AUTHORING.md`, "Function problems".

`ProblemEdit` replaces every editable field at once:

```json
{ "title": "A plus B", "slug": "a-plus-b", "statement_md": "...", "time_limit_ms": 1000, "memory_limit_mb": 256,
  "checker": "tokens", "epsilon": 1e-6, "checker_source": "",
  "reference": { "language": "cpp17", "source": "..." }, "brute": null, "validator": null,
  "tags": ["math"], "difficulty": "easy", "samples": [1, 2],
  "subtasks": [ { "points": 40, "title": "Small numbers", "tests": "3-4" } ], "reason": "" }
```

- `starters` (optional) replaces the starter code by language (`cpp17`, `java21`, `python3`, `node22`, at most 4 KB each); left out, the stored starters are kept. A change makes a revision but not a judging change.
- `mode`, `locked_top` and `locked_bottom` (optional, v2.0.2) replace the problem's; each one left out keeps its stored value, so an older editor cannot erase them. For `function`, every offered language needs a non-blank locked top, a locked bottom and a starter, each at most 4 KB, and the reference and brute force must be in offered languages (`400` with `fields.mode`, `fields.locked_top`, `fields.locked_bottom`, `fields.starters`, `fields.reference` or `fields.brute`). For `whole`, locked code sent is dropped. The mode and the locked code are part of the content hash, so a change needs validation again and makes a revision.

- A `brute` or `validator` with empty source counts as none. Subtasks are numbered in the order sent; each `tests` range list is stored in its shortest form (`"3, 4, 5"` becomes `"3-5"`).
- `generator` (`{language, source}` or `null`) and `plan` may be sent too. Leave both out to keep the generator, the plan and each subtask's `generator_args`, so an editor that does not show them cannot erase them. Send either to replace them: the one left out keeps its stored value. `null`, or empty source, removes the generator, and the plan must then be empty.
- `reason` (at most 500 characters) is required, `400` with `fields.reason`, when the save changes a problem that `live_contests` names; it is recorded on the new revision.
- A save that changes the statement, the reference or the brute force removes the `ai draft` tag and withdraws "validated". A change to the reference or the brute force also marks the problem as having a person's solution, which a contest needs before it takes an AI problem without a reason. The generator and the plan are not part of the content hash.

`Validation`:

```json
{ "id": 12, "state": "failed", "content_hash": "9f2c...", "current": true,
  "queued_at": 1792183192359, "finished_at": 1792183230000, "queue_position": null,
  "compile": [ { "role": "reference", "verdict": "OK", "output": "" } ],
  "tests": [ { "idx": 4, "role": "reference", "verdict": "WA", "time_ms": 3, "memory_kb": 1024,
               "message": "Token 1 differs: expected \"7\", found \"8\"." } ],
  "summary": { "passed": false, "reference_passed": 5, "reference_total": 6,
               "brute_agreed": 6, "brute_total": 6, "brute_unchecked": 0, "brute_unchecked_tests": [],
               "validator_passed": 6, "validator_total": 6, "max_time_ms": 3, "time_limit_ms": 1000,
               "reference_language": "cpp17", "time_factor": 1,
               "problems": ["Test 4: reference solution got wrong answer. Token 1 differs: expected \"7\", found \"8\"."],
               "warnings": [] },
  "error": null }
```

- `state`: `queued` (`queue_position` counts from 1), `running`, `passed`, `failed`, or `error` (the run could not finish; `error` says why and `summary` is `null`). `current` is false when the problem changed since this validation was asked for.
- `role` is `reference`, `brute`, `validator` or `checker` (only in `compile`). Compile verdicts are `OK` or `CE`; test verdicts are `AC`, `WA`, `TLE`, `MLE`, `RE`, `OLE`, `IE` or `SK` (a brute force that ran out of time). `message` is a checker comment or the end of a validator's error output, at most 256 bytes.
- The server computes `summary` from the recorded results. `time_limit_ms` there is the problem's limit times the reference language's time factor. `brute_unchecked` counts the tests the brute force did not finish, so nothing cross-checked their output; when fewer than half of the tests were cross-checked, validation fails.

### Deleted problems

`POST .../delete` keeps the row as a tombstone and clears what only the working copy needs. The owner may delete any problem; an admin only a problem with no contest row and no submission or run (validation and generation jobs do not count). Nobody, the owner included, may delete a problem while a contest that holds it has not ended (draft, scheduled or running). In one transaction the server writes the audit row, sets `deleted`, `archived`, `deleted_at` and `deleted_by`, moves the slug (`<slug>-deleted-<id>`; the original is `archived_slug`, and for a problem that was already archived the true original stays there), clears the tests, subtasks, solutions, checker, generator and starter code, and closes the problem's waiting or running validation and generation jobs with the reason "The problem was deleted.". Revisions, their tests, submissions and contest rows are never touched, so ended contests still read. There is no restore.

- Lists skip a tombstone (`GET /api/admin/problems`, even with `archived=1`); the Deleted list above shows it.
- In contests, `problems[]` of the student contest, `AdminContest` and `ProblemStats` carry `deleted: true` (left out otherwise), and the pinned statement stays readable. The workspace of a deleted problem answers 200 with `can_submit: false` and `refusal` "This problem was deleted. Your earlier submissions are still listed.". `ready` and `update_available` are false.
- `PUT .../problems` of a contest still refuses to drop a problem from a contest whose hidden tests practice showed; it also refuses to keep or add a deleted problem (400 `fields.problems`: "The problem for label A was deleted. Remove it from the contest.").

### Errors

| Route | Status and code | When |
|---|---|---|
| delete | 403 `not_allowed` | an admin asks to delete a used problem: "Only the site owner can delete a problem that has been used. Archive it instead." A role below admin gets the same code from the route's guard: "You do not have access to this." |
| delete | 409 `in_unended_contest` with `existing` (the contests) | "This problem is in contests that have not ended: <names>. Remove it from them or wait until they end." |
| every write, open and export of a deleted problem; delete again | 409 `deleted` | "This problem was deleted and cannot be changed." Covers edit, tests, validate, generate, generate-inputs, restore, import with `on_conflict=replace`, export and `GET /api/admin/problems/{id}` |
| Submit, Run, contest rejudge, the bank workspace of a deleted problem | 409 `deleted` | "This problem was deleted. Your earlier submissions are still listed." |
| create, update | 400 `bad_request` with `fields` | a field is invalid. Keys are the JSON names, plus `subtasks.N.points`, `subtasks.N.title`, `subtasks.N.tests` and `subtasks.N.generator_args` (N from 0) |
| import, tests | 415 `bad_request` | `Content-Type` is not `application/zip` or `application/x-zip-compressed` |
| import, tests | 413 `too_large` | the zip is larger than 32 MB |
| import, tests | 400 `bad_pack` with `problems` | anything wrong with the archive or its contents |
| import | 409 `conflict` | a problem with the pack's slug exists |
| restore | 409 `conflict` with `fields.slug` and `suggested_slug` | another problem now uses the slug the restore would give back (or the one chosen) |
| restore | 400 `bad_request` with `fields.slug` | a chosen slug breaks the slug rule |
| import, tests, export | 429 `busy` (`Retry-After: 5`) | another pack is being processed; one runs at a time |
| update, import replace | 409 `mode_locked` | the save changes the mode of a problem a student has a submission, run or draft on: "This problem already has submissions or drafts, so its mode cannot change. Make a new problem instead." |
| validate | 409 `not_ready` with `problems` | no tests, no subtask, tests outside the subtasks, or tests without an expected output |
| generate | 409 `not_ready` with `problems` | no tests, no reference, a generation still queued or running, or (with `all` false) no output missing; with `then_validate`, also anything else that stops validation. 400 when `all` and `then_validate` are both set |
| generate-inputs | 409 `not_ready` with `problems` | no generator, no planned tests, no reference, or an input or output generation still queued or running |

- Asking to validate again while a validation of the same content is queued or running returns that one. A queued validation of older content ends in `error`: "A newer version of the problem was sent for validation."
- A failing validation of exactly the validated content withdraws "validated" (for example after a judge upgrade made the reference slower).

### Output generation

`POST .../generate` runs the reference solution on the problem's inputs on the judge and makes what it prints the expected outputs. `{"all":false}` fills only missing outputs; `{"all":true}` replaces every output (the editor's "Regenerate all outputs" asks first); `{"then_validate":true}` is the editor's Validate on a problem with missing outputs: it fills them and, when all arrived, queues the validation (`summary.validating` is then true). The job uses the problem as stored.

`Generation`: `{id, state, all, queued_at, finished_at, results: [{idx, verdict, time_ms}], compile_output, summary: {applied, problems, validating?}, error}`. `state` is `queued`, `running`, `done` or `error`. A result `OK` means its output was uploaded. `summary.problems` says, one sentence each, what was not applied.

- One generation per problem at a time. The job records the content hash when queued; if the problem changed before it finished, nothing is applied. Outputs of the tests that passed are applied even when others failed. Applied outputs change the content hash, so the problem must be validated again.

### Input generation

`POST .../generate-inputs` runs the problem's generator on the judge once per planned test (argv: seed, then the test's args) and stores what it prints as that test's input. When every planned test got an input, output generation is queued, and when every output arrived, validation: one press runs the whole chain.

`InputGeneration`: `{id, problem_id, state, planned, queued_at, finished_at, results: [{idx, verdict, message?}], compile_output, summary: {applied, generating_outputs, problems}, error, server_now}`. `summary.applied` is 0 or `planned`: nothing is applied unless every planned test got an input. `message` is the end of the generator's error output.

- Inputs replace any test with the same number and clear its expected output until output generation fills it. The job records the content hash and a plan hash (generator plus plan) when queued; if either changed before it finished, nothing is applied.
- Generator limits: 5 s per test before the language factor, 256 MB, 16 MB of output per test.
- Each change of the job also reaches the organiser who queued it as an `input_generation` event.

## Battles: problem flag and pool (v2.2.0, stage C)

These routes decide which bank problems a battle may draw. A problem is eligible when it is allowed in battles with at least one topic, is validated, is not deleted or archived, and is not pinned in a contest that is still open for someone (drafts, upcoming and running contests, and closed contests where a personal extension is still running; an archived contest does not count). Topics come from a fixed list of 14: `arrays`, `strings`, `math`, `greedy`, `sorting`, `binary-search`, `two-pointers`, `hashing`, `stacks-queues`, `recursion`, `graphs`, `trees`, `dynamic-programming`, `bit-manipulation`.

| Route | Who | Request | Success |
|---|---|---|---|
| `PUT /api/admin/problems/{id}/battle` | organiser | `{"allowed":true,"topics":["arrays","math"]}` | 200 `{"id":3,"battle_allowed":true,"battle_topics":["arrays","math"]}`. Repeated topics are kept once. It writes those two columns only: `content_hash`, revisions, validation and `updated_at` do not change. Turning it off may keep the topics. Returns 422 `ai_draft` with `This problem is an AI draft that nobody has reviewed or accepted. Review it, or accept it without review, before allowing it in battles.` when the problem is an unaccepted AI draft |
| `GET /api/admin/problems/battle-pool` | organiser | | 200 `Pool` |
| `GET /api/battles/topics` | signed in | | 200 `{"topics":[{"id":"arrays","name":"Arrays"}]}`, in display order |
| `GET /api/battles/pool` | signed in | | 200 `Pool` |

`Pool` counts eligible problems and names none, so a student learns no title and no id:

```json
{ "eligible": 5,
  "topics": [ { "id": "arrays", "name": "Arrays", "easy": 2, "medium": 1, "hard": 0, "unset": 0, "total": 3 } ] }
```

- `eligible` is the number of distinct problems. Every topic of the list appears, with zero counts when it has no problem. A problem with several topics counts under each one, so the topic totals can add up to more than `eligible`.
- `unset` counts eligible problems whose difficulty is empty. Only a room with difficulty `mixed` can draw them.
- Refusals of `PUT .../battle`: 400 `bad_request` with `fields.topics` when `allowed` is true and no topic is sent ("Choose at least one topic before allowing the problem in battles.") or a topic id is not on the list ("Choose topics from the list."); 404 `not_found` for a problem that does not exist; 409 `deleted` for a deleted problem.
- The two student routes answer `404 not_found` for every role while the `battles_on` setting is off (the default). The two organiser routes do not depend on the switch, so a bank can be prepared first. Signed out is 401 and a student on an organiser route is 403, as everywhere.
- The Add problems route (`POST /api/admin/contests/{id}/problems/add`) answers with one more field, `battle_note`: `"running"` when an added problem is in a running battle, `"recent"` when one was used in a battle that started in the last 30 days, `""` otherwise. When the check fails the problems are still added, the error is logged and the note is `""`.

### Battles: names, settings (v2.2.0, updated v2.2.5)

| Route | Who | Request | Response |
|---|---|---|---|
| `GET /api/battles/me/name` | signed in | | 200 `{"name":"Asha"}`. The first read makes the default name (see below) |
| `PUT /api/battles/me/name` | signed in | `{"name":"Fast Fox"}` | 200 `{"name":"Fast Fox"}` (trimmed, runs of spaces squeezed) |
| `GET /api/admin/battles/settings` | admin, owner | | 200 `{"on":false,"players_max":15,"during_contest":true,"leaderboard_shown":false}` |
| `PUT /api/admin/battles/settings` | owner | any of `{"on":true,"players_max":10,"during_contest":false}` | 200 the settings after the change. Keys not sent keep their value. `leaderboard_shown` is not accepted here (use `PUT /api/admin/battles/leaderboard`) |
| `POST /api/admin/battles/names/{user}/reset` | admin, owner | | 200 `{"name":"Asha"}`, the default name again |
| `PUT /api/me/leaderboards` | signed in | `{"hidden":true}` | 200 `{"hidden":true}`. `GET /api/me` carries `leaderboards_hidden` |

- Name rules: 3 to 20 characters of ASCII letters, digits, space, `_` and `-`; unique ignoring case; not another account's full real name (staff accounts included, your own is allowed); no whole word from the blocked list. Refusals: 400 `bad_request` "Use 3 to 20 letters, digits, spaces, _ or -." or "That name is not allowed. Try another."; 409 `name_taken` "That name is taken. Try another." The blocked list is `server/internal/battles/blocked_words.go`: 48 whole words (English and transliterated Hindi) approved by the owner; only whole words match, so "Hancock" is allowed.
- Default name: the first word of the account name cut down to allowed characters; "Player" when fewer than 3 are left; on a clash the smallest number from 2 that makes it unique, kept within 20 characters ("Asha", "Asha2").
- Every signed-in role (students and staff) gets a battle name and plays rated battles (V225-8, V225-9). Both name routes answer 404 for everyone while `battles_on` is off.
- The settings and name-reset routes work whatever the switch says. `players_max` is a whole number from 2 to 15, else 400 `bad_request` "Players per room must be a whole number from 2 to 15."
- Settings changes and name resets each write a site audit row (`battles_settings_changed`, `battle_name_reset`). Keeping someone out of battles uses a `battles` (or `site`) ban in `/api/admin/bans`, which also removes them from waiting rooms in the same transaction; the old `/api/admin/battles/blocks/{user}` routes are gone.
- Names in rooms and boards: admins and owners see the real name with the battle name beside it; students and organisers see the battle name only (`battles.Present`).

### Battles: rooms (v2.2.0, stage E)

A room is one battle from its waiting time to its end. A host makes it, others join with its 4-character code (letters and digits without I, L, O, 0 and 1), the host starts it, and it ends by the timer, when everyone is finished, or when the host or an admin ends it. The room's `id` is in every answer: once a room has ended its code is free again and only the id names it. Times are Unix milliseconds. Judging, scoring and ratings are not built yet: Submit and Run come in the next stage.

| Route | Who | Request | Answer |
|---|---|---|---|
| `POST /api/battles/rooms` | student | `{"topics":["arrays"],"difficulty":"mixed","problems":3,"minutes":30,"rated":true}` | 201 `Room`. `difficulty` is `easy`, `medium`, `hard` or `mixed` (default). `rated` defaults to true |
| `GET /api/battles/rooms/{code}` | student | | 200 `Room` |
| `PUT /api/battles/rooms/{code}` | host | same body as Create | 200 `Room`; only while the room waits |
| `POST /api/battles/rooms/{code}/join` | student | | 200 `Room`. Also puts back a player who left |
| `POST /api/battles/rooms/{code}/leave` | player | | 200 `Room` |
| `POST /api/battles/rooms/{code}/start` | host | | 200 `Room`, now running |
| `POST /api/battles/rooms/{code}/end` | host | | 200 `Room`, `ended` (or `closed` when it never started) |
| `POST /api/battles/rooms/{code}/give-up` | player of a running room | | 200 `Room` |
| `POST /api/admin/battles/{id}/end` | admin, owner | | 200 `Room`, ended by `admin`. Works whatever the battles switch says |

`Room`: `{"id","code","state","topics","difficulty","problem_count","minutes","rated","created_at","started_at","ends_at","ended_at","ended_by","players_max","players":[{"name","battle_name"?,"host","me","left","gave_up","finished","solved"}],"problems":[{"position","title"}],"you":{"host","player","left","gave_up"},"server_now","note"?}`.

- `state` is `waiting`, `running`, `ended` or `closed`. `started_at`, `ends_at` and `ended_at` are null until they happen. `ended_by` is `timer`, `all_finished`, `host` or `admin`. `rated` is the host's choice; whether the battle counts for ratings is decided at the end (a later stage).
- `problems` is empty until the room starts, then lists titles only. Tests, statements and sources are never in a room answer.
- Players are shown through the same rule as everywhere: a student sees the battle name in `name` and no `battle_name`; an admin or owner sees the real name in `name` with `battle_name` beside it. `me` marks the caller. `finished` is true for a player who gave up, or who solved every problem and has not left; a player who left without giving up is not finished.
- `note` appears when the room differs from what the host asked for: Create lowers `problems` to the number of matching eligible problems ("Only 2 matching problems are available, so the room asks for 2."), and Start says when fewer problems matched by then.
- Who can read a room: any student can read a waiting room by its code (to see it before joining); a running room is read only by its players. Every signed-in role (student, organiser, admin, owner) can create, join and play, and has a battle name; a user id that names no account is 404 "There is no such account.". An ended or closed room has no code: `GET .../rooms/{code}` is 404 for it.
- Create rules: topics must be on the fixed list and each needs at least one eligible problem; `problems` is 1 to 5; `minutes` is 10 to 90; at least one eligible problem must match the topics and difficulty. A student has at most one open room as host, and cannot be in two rooms at once (a host who left still hosts).
- Start picks problems that match the topics and difficulty, putting ones a player solved in an earlier battle last, and pins each problem's current validated revision. Players who left while the room waited are dropped. A second Start is 409.
- Give up is final. A player who gave up can still leave and rejoin and still watches.
- Join is one transaction: the room must be waiting, under `players_max` (the settings route) and the student not blocked. A player who left may rejoin until the end, including a running room.
- Limits: 10 rooms created per hour per student (counted from stored rows), 30 joins per hour per student (in memory, reset by a restart): 429 `rate_limited`.
- The battle sweep runs every 10 seconds on the server: it ends running rooms at `ends_at` (`timer`), ends rooms where every player is finished (`all_finished`), and closes rooms that waited 30 minutes.
- Refusals: 400 `bad_request` (the message says which field); 403 `battle_blocked` "You can't play battles right now. Ask an admin." with `error.ban` `{scope, until}` (never the reason); 403 `not_host`; 404 `not_found`; 409 `contest_running` "Battles can't start while a contest is running. Try again after it ends." (when `battles_during_contest` is off and a contest is in progress); 409 `has_open_room`, `in_other_room`, `room_full`, `not_waiting`, `not_running`, `not_open`, `not_player`, `no_players`, `no_problems`, `gave_up`; 429 `rate_limited`; 503 `code_busy` "Try again." after 10 codes were taken. A contest is in progress when it is published, not archived, started, and not yet over for everyone.
- Every student room route answers 404 while `battles_on` is off.

### Battle judging (stage F)

A player of a running room sends code for one of its problems by position (1 to the number of problems in the `Room`). All four routes are student routes, answer 404 while `battles_on` is off, and refuse anyone who is not a player of that running room (409 `not_player`), who gave up (409 `gave_up`), who is under a battles or site ban (403 `battle_blocked`), or when the room's time is up (409 `time_up`).

| Route | Who | Request | Answer |
|---|---|---|---|
| `GET /api/battles/rooms/{code}/problems/{position}` | player, also one who gave up | | 200 `BattleWorkspace`: the practice workspace's fields (`problem_id`, `title`, `statement_md`, `time_limit_ms`, `memory_limit_mb`, `languages`, `samples`, `starters`, `mode`, `locked_top`, `locked_bottom`, `locked_code`, `draft`, `server_now`) from the pinned revision, with `submissions` holding the player's own Submits on this problem, newest first, 20 at most, as `BattleSubmission`. Samples only, never a hidden test |
| `POST /api/battles/rooms/{code}/problems/{position}/submit` | player | `{"language":"cpp17","source":"..."}` | 201 `BattleSubmission`, `state` `queued` |
| `POST /api/battles/rooms/{code}/problems/{position}/run` | player | `{"language":"cpp17","source":"...","input":"..."}`; `input` is optional, without it the samples run | 201 `BattleSubmission` |
| `PUT /api/battles/rooms/{code}/problems/{position}/draft` | player | `{"language":"cpp17","source":"..."}` | 204. One draft per player and problem |
| `GET /api/battles/submissions/{id}` | author only | | 200 `BattleSubmission`; 404 for anyone else |

`BattleSubmission`: `{"id","position","kind","language","source","state","verdict","solved","failing_test","created_at","judged_at","compile_output"?,"results"?,"error"?,"server_now"}`.

- `kind` is `submit` or `run`. `state` is `queued`, `running`, `done` or `error`. `verdict` is empty until judged, then the judge's code (`AC`, `WA`, `TLE`, `MLE`, `RE`, `CE`, `IE`), or `judge_error` when the job failed (state `error`). `solved` is true only for a Submit with every subtask at full points. `failing_test` is the number of the first failing test, or null.
- A Submit answer never carries a hidden test's input, expected output or the program's output: no `results`, no `expected`, no `output`. A Run lists `results` for the samples (label, verdict, time, the program's output and the expected output, as the practice workspace does) or for the player's own input; stderr is never shown. `compile_output` is shown only for whole-program problems, since compiler output of a function problem quotes the locked code around the player's.
- Battle jobs judge the revision the room pinned at Start, so editing the problem mid-battle changes nothing for the players.
- One Submit per player waits for its verdict: a second is 409 `submit_pending`. One Run at a time per player (409 `run_pending`), at least 2 seconds apart (429 `rate_limited`). A Submit is accepted only if the server clock is before `ends_at` in the same transaction that writes it; after that, 409 `time_up`, even before the sweep has marked the room ended.
- A Submit still unjudged 30 minutes after its room ended becomes `judge_error`. A job that finishes later changes nothing.
- Other refusals: 400 `bad_request` (language, size over 64 KB, text not UTF-8, a problem that does not take that language), 404 `not_found` (no such position), 409 `not_ready` (the pinned problem cannot be judged).
- Submitted code, drafts and the payloads of battle jobs are emptied 30 days after the room ended (see `docs/OPERATIONS.md`). Verdicts stay.

### Battle scoring, ratings and results (v2.2.0, stage G)

A battle is scored by the battle sweep once it has ended and none of its Submits is still being judged (a Submit still unjudged 30 minutes after the end becomes a judge error first). The scoring rules and the rating formula are in `docs/ARCHITECTURE.md`, "Battle scoring and rating (stage G)". Times are Unix milliseconds; `seconds` fields are whole seconds. Student routes answer 404 `not_found` for every role while `battles_on` is off; admin and owner routes do not depend on the switch.

| Route | Who | Body | Answer |
|---|---|---|---|
| `GET /api/battles/me` | signed in | | 200 `Me` |
| `GET /api/battles/leaderboard` | signed in | | 200 `{"rows":[{"place","name","rating","battles","me"?}]}`; 404 while the leaderboard is hidden |
| `GET /api/battles/battles/{id}` | player of that battle, or staff | | 200 `Results` of an ended room |
| `PUT /api/admin/battles/leaderboard` | admin, owner | `{"shown":true}` | 200 `{"shown":true}`; 400 when `shown` is missing |
| `GET /api/admin/battles?page=1` | admin, owner | | 200 `{"total","page","per":25,"rows":[BattleRow]}`, newest first |
| `GET /api/admin/battles/{id}` | admin, owner | | 200 `Results` with real names; 404 for a room that has not ended |
| `GET /api/admin/bans?scope=&active=1&contest_id=` | organiser, admin, owner | | 200 `{"bans":[Ban]}`, newest first; an organiser sees only `contest` bans of contests they organise |
| `POST /api/admin/bans` | organiser (scope `contest` in a contest they organise), admin, owner | `{"email","scope":"site\|contests\|contest\|battles","contest_id"?,"until"? (unix ms),"reason" (10 to 500 characters)}` | 201 `Ban`; 403 `scope_not_allowed` (an organiser outside their contest, a role that may not ban that person); 404 `no_account`; 409 `already_banned`; 422 `contest_required`; 400 for a bad reason or an end date in the past. A contest ban is also written to the contest audit (`ban`) |
| `POST /api/admin/bans/{id}/lift` | the roles that may make that ban | `{"reason"}` | 204; 403 `scope_not_allowed`; 404 `not_found`; 409 `not_active` (already lifted or ended). A contest ban is also written to the contest audit (`ban_lifted`) |
| `GET /api/admin/battles/players` | admin, owner | | 200 `{"players":[{"user_id","name","email","battle_name","rating","battles","streak","best_streak","last_battle","blocked"}]}`, every account (students and staff) by name; `blocked` is true while a battles or site ban is in force; rating is 1200 before a first rated battle |
| `PUT /api/admin/battles/ratings/{user}` | owner | `{"rating":1500,"reason":"seeded from the old league"}` | 200 `{"rating":1500}`; 400 for a blank reason, one over 200 characters or a rating outside -5000 to 5000; 404 for an id with no account |

- `Me`: `{"rating","last_change","streak","best_streak","battles","history":[{"battle_id","at","before","after","place","rated"}],"adjustments":[{"delta","at","note"}]}`. `adjustments` are staff rating edits, newest first, at most 50, each with the note "Adjusted by staff"; the reason and the person are never sent. `last_change` is the change in the most recent rated battle, null before the first. `history` is the last 50 finalised battles, newest first; an unrated battle has `before` equal to `after`.
- `Results`: `{"id","code","minutes","problem_count","started_at","ended_at","ended_by","finalised","rated","unrated_reason"?,"players":[...]}`. `unrated_reason` is `host_chose`, `admin_ended`, `host_ended` or `too_few_solvers`. A player is `{"name","battle_name"?,"user_id"?,"me","place","solved","seconds","wrong","penalty_seconds","solves":[{"position","seconds"}],"judge_error","left","gave_up","before"?,"after"?,"change"?,"weight_note"?}`. `seconds` is the total time including `penalty_seconds` (5 minutes for each wrong submission on a problem the player later solved). Before the room is finalised, `finalised` is false and the places are worked out live with no `before`, `after` or `change`. Students and organisers see the battle name only; admins and owners see the real name with `battle_name` beside it, and `user_id`. A student who was not in the battle gets 404.
- `BattleRow`: `{"id","code","state","host","host_battle_name","players","minutes","created_at","started_at","ended_at","ended_by"?,"finalised","rated","unrated_reason"?}`.
- `Ban`: `{"id","user_id","email","name","scope","contest_id","contest_title","reason","by_email","at","until","lifted_at","lifted_by_email","lift_reason","active"}`. Students never receive `reason`.
- The leaderboard lists accounts (students and staff) with at least one rated battle, best rating first, by battle name; equal ratings share a place; people who hid themselves on their profile are left out; at most 100 rows.
- Two site audit actions: `battle_rating_edited` (details: user id, before, after; the reason stays with the adjustment row) and `battle_leaderboard` (details: shown). Setting the leaderboard to the value it already has writes nothing.

## Contest points (v2.2.0, stage I)

A graded contest earns contest points. The sweep that writes them, and why points only go up, are in `docs/ARCHITECTURE.md`. Every route here answers `404 not_found` ("This API route does not exist.") while the `points_on` setting is off, for every role, with one exception: the owner's switch itself (`GET` and `PUT /api/admin/points/settings`), which must stay reachable so points can be switched on again. A role below the route's gets `403` (and signed out `401`) before the switch is looked at.

| Route | Who | Request | Success |
|---|---|---|---|
| `GET /api/points/me` | signed in | | 200 `Me` |
| `GET /api/points/leaderboard` | signed in | | 200 `{"shown":true,"rows":[{"place":1,"name":"Asha Rao","points":212,"contests":3}],"me":{"place":4,"points":150,"contests":2}}`. 404 for a student while the leaderboard is hidden (the default); admins and the owner always read it, with `shown` telling which. Each row may carry `"me":true` on the viewer's own row. `me` is the signed-in person's own line; `place` is 0 when they are hidden from the public list. At most 200 rows |
| `PUT /api/admin/points/leaderboard` | admin, owner | `{"shown":true}` | 200 `{"shown":true}`. `shown` is required (400 otherwise) |
| `GET /api/admin/points/players` | admin, owner | | 200 `{"players":[{"user_id":7,"name":"Asha Rao","email":"asha@college.edu","total":212,"contests":3,"hidden":false,"last_activity":1792311000000}]}`, every student, highest total first; `last_activity` is the latest award or adjustment (0 when none) |
| `PUT /api/admin/points/{user}` | owner | `{"total":120,"reason":"Appeal upheld"}` | 200 `{"user_id":7,"before":150,"total":120}`. Sets the total; it is stored as an adjustment of the difference, with the reason, who made it and a site audit row `points_adjusted` that carries the old and new totals but not the reason |
| `GET /api/admin/points/settings` | admin, owner | | 200 `{"points_on":true,"leaderboard_shown":false}`. Answers while points are off |
| `PUT /api/admin/points/settings` | owner | `{"points_on":false}` | 200 as the `GET`. Answers while points are off. Switching off stops the sweep and keeps every stored award; a change writes a `points_switched` site audit row |

`Me`:

```json
{ "total": 150, "contests": 2,
  "awards": [ { "contest_id": 4, "title": "Week 6", "place": 3, "field": 20, "points": 91, "at": 1792311000000, "removed": false },
              { "contest_id": 2, "title": "Week 4", "place": 1, "field": 18, "points": 100, "at": 1791000000000, "removed": true,
                "note": "Removed after integrity review" } ],
  "adjustments": [ { "delta": 25, "at": 1792400000000, "note": "Adjusted by staff" } ] }
```

- `total` is the awards that are not removed plus the adjustments, never below 0. `contests` counts the awards that are not removed. `awards` is newest first and the screen reads each as "Best result: place `place` of `field`". A removed award is listed with its note and does not count. An adjustment shows its amount and a fixed note; the reason and the person are for staff and stay out of this route.
- `PUT /api/admin/points/{user}` refusals: 400 `bad_request` for a total below 0 ("A total can't be below 0."), no `total`, or no reason ("Write the reason for the change.") or one over 500 characters; 404 `not_found` for a person who is not a student or an id that is not a number.
- A student who hides themselves from leaderboards (the `leaderboards_hidden` setting of the person) is left out of `rows` but still reads their own line in `me`.
## AI wizard (organiser)

The wizard drafts a problem from a brief or from pasted text, with Anthropic, OpenAI, Google Gemini, OpenRouter or Groq. The routes are mounted when the server has the wizard's state (always in a normal build). Every answer carries `server_now`. A provider key is pasted per session and held in the server's memory only, for 2 hours, tied to the session and the provider: never stored, logged, sent to the judge or shown back. A session may hold one key per provider. Signing out, signing in again in the same browser, or a restart forgets them. Bodies of the key route are never logged.

| Route | Request | Success |
|---|---|---|
| `GET /api/admin/ai/providers` | | 200 `Providers` |
| `GET /api/admin/ai/models` | `?provider=openai`, and `&refresh=1` to list again instead of using the session's copy | 200 `Models` |
| `GET /api/admin/ai/key` | | 200 `KeyStatus` |
| `PUT /api/admin/ai/key` | `{"provider":"openai","key":"...","model":"gpt-..."}` | 200 `KeyStatus` |
| `DELETE /api/admin/ai/key` | `?provider=openai` forgets that provider's key; without it, every key of the session | 204 |
| `POST /api/admin/ai/wizard` | `WizardRequest`, at most 256 KB | 202 `{"wizard_id":"3f9c...","server_now":...}` |
| `GET /api/admin/ai/wizard/{id}` | | 200 `Wizard` |
| `GET /api/admin/ai/wizard/{id}/answer` | | 200 `{text, cut, reasons, kind, java_lists, rewrite_of?, repairs}`; 409 `not_finished`; 404 as for the run (v2.1.1) |
| `POST /api/admin/ai/drafts` | `{answer, kind, java_lists}`, at most 4 MB | 201 `{"problem_id":1}`; 400 `invalid_answer` with `problems`; 413 `answer_too_large`; 429 `busy` (v2.1.1) |
| `POST /api/admin/ai/answers/open` | `{text, kind?, java_lists?}`, at most 4 MB | 200 `{answer, kind, java_lists, repairs, reasons}`; 400 `invalid_answer_file`, `bad_request`; 413 `answer_too_large`; 403 below admin (v2.1.1) |

`Providers`: `{providers: [{id, name, has_key, model, active_until, other, has_list}], active_provider, server_now}`. The order is fixed: `anthropic`, `openai`, `gemini`, `openrouter`, `groq`; `other` is true for the last two (they sit under "Other providers" in the key form) and `has_list` says the host lists its models (false means the model id must be typed); a build made with the `fakeai` tag adds `fake` in testing mode, which needs no key and answers with canned problems. `model` is the model id saved with the key, `""` when none was chosen. `active_provider` is the one whose key or model was saved last, `null` without a key.

`Models`: `{provider, models: [{id, name}], listed_at, server_now}`: the provider's own list, filtered to models that can write a problem (Anthropic: structured outputs, adaptive thinking and effort `high`; OpenAI: `gpt-` and `o`-digit ids that are not audio, image, embedding or similar; Gemini: `generateContent` models that are not embedding, image, audio, live or Gemma). The list is a hint: the key form takes any model id the provider's own lookup finds.

`PUT /api/admin/ai/key`: `provider` is required. `key` is required unless the session already holds one for the provider; left out, the held key stays and only the model changes. `model` is at most 128 characters of letters, digits and `. _ - :` (a leading `models/` is dropped). Empty means "no model yet": the key is checked by listing models. With a model, the key and the model are checked together by the provider's model lookup. Neither check costs tokens. A successful save makes this provider the active one.

`KeyStatus` also carries `custom_prompt` (boolean): true when `PODIUM_AI_PROMPT_FILE` replaces the wizard's authoring rules. The text is never sent.

`GET /api/admin/problems/pack-prompt` (organiser and up) returns 200 `{"prompt":"..."}`: the text an organiser gives to any AI so it returns a pack for Import pack. It is built from an embedded template filled with the importer's own limits and file names, and teaches pack format 1 for a whole problem and format 4 for a function problem, with an example pack of each. Its first line is a stamp, "Podium <release> pack prompt, pack formats 1 and 4", with no release for a plain dev build. No request body or parameters. Saved pack rules and preferences are applied (see AI prompts).

`KeyStatus`: `{active, provider, model, active_until, providers: [{id, name, has_key, model, active_until, models, other, has_list}], server_now}`; without a key, `active` is false and `provider` is `anthropic`.

`WizardRequest`: `{"mode":"brief","brief":{"topic","difficulty","constraints","subtasks"}}` or `{"mode":"paste","text":"..."}`. `difficulty` is `easy`, `medium` or `hard`; `topic` is required; each brief field is at most 2,000 characters and `text` at most 20,000. An optional `provider` picks which of the session's keys to use. An optional boolean `review` (v2.1.1, missing means false) keeps the answer for review instead of creating a draft (see "Review before saving" below).

`Wizard` (the organiser's own runs, kept in memory for an hour after the end): `{id, kind: "generate", state, problem_id?, provider, model, started_at, server_now, error?: {code, message, reasons}}`. `state` is `thinking`, then `draft_created`, `review` (v2.1.1: a run with `review` ended and holds its answer, no `problem_id`) or `error`. On success the draft is a new problem (origin `ai`, tag `ai draft`) and input generation is queued for it at once. The same object reaches the organiser as a `wizard` event when the run ends. The call runs in the background, at most 6 minutes for both attempts together (v2.1.1; before, 3 minutes), so the retry gets the time left.

`GET /api/admin/ai/wizard/{id}/answer` (v2.1.1) returns what the provider sent back for a finished run, for "What the AI sent back" on the wizard page: `{"text": "...", "cut": false, "reasons": []}`. `text` is the provider's latest answer as it arrived, before Podium's repairs, with the session's key removed and then cut to 200 KB (`cut` says it was); a retry that times out keeps the first attempt's text. `reasons` are the run's error reasons, `[]` when it made a draft. Only the person who started the run can read it: anyone else, a missing run and a run that ended over an hour ago get the same 404 as `GET /api/admin/ai/wizard/{id}`; a run still thinking gets 409 `not_finished`. The text lives in server memory only, never in the database or the `wizard` event, and each person keeps at most one: starting a new run drops it.

| Status and code | When |
|---|---|
| 400 `bad_request` | an unknown provider, mode or difficulty; an empty topic or text; a field over its limit; a malformed model id; no key when the session holds none for the provider |
| 400 `bad_key` | the key check failed; `message` is a sentence for people, never the key or the provider's raw answer |
| 409 `no_key` | the session holds no key for the provider |
| 409 `no_model` | the key was saved without a model |
| 429 `busy` (`Retry-After: 10`) | "One AI request at a time. Wait for the current one to finish." |
| 502 `provider_error` | the provider refused the model listing |
| 404 `not_found` | another organiser's run, an unknown id, or a run that ended over an hour ago or before a restart |

A run's `error.code` is one of `key_refused`, `no_quota`, `no_access`, `model_not_found`, `unsupported_model`, `rate_limited`, `unavailable`, `bad_request`, `refused` (the model declined), `cut_off` (too long, after one shorter retry), `invalid_answer` (with `reasons`, after one retry with them), `timeout`, `canceled`, `input`, `not_found` or `internal`. The messages name the provider and say what to do, for example "OpenAI refused the key. Check it and paste it again."

### AI edit of a problem (organiser, v2.0.2)

An organiser or above asks a model to edit one problem. The key and provider are the wizard's (the session's in-memory keys). The model receives the problem's exported pack files except `tests/`, plus the instruction, as data. A draft lives in server memory for an hour, is used once, and holds text files only. Accept also refuses (409 `changed`) when the tests changed since the draft. Nothing is saved until Accept.

| Route | Request | Success |
|---|---|---|
| `POST /api/admin/problems/{id}/ai-edit` | `{"instruction": "...", "provider": "anthropic"}` (instruction 1 to 4,000 characters; `provider` may be left out to use the active key), at most 256 KB | 200 `{"draft_id","summary","files":[{"path","status","before","after"}],"provider","model","server_now"}`; `status` is `changed` or `added`; only changed files are listed |
| `POST /api/admin/problems/{id}/ai-edit/{draft}/accept` | none | 200 `{"problem_id","validation_queued","not_ready":[...]}` |
| `DELETE /api/admin/problems/{id}/ai-edit/{draft}` | none | 204, also for an unknown draft |

The call waits for the model, for at most 3 minutes, and takes the admin's one AI slot (429 `busy` otherwise).

| Status and code | When |
|---|---|
| 400 `bad_request` | empty, too long or invalid instruction |
| 401, 403 `forbidden` | signed out, or a student |
| 404 `not_found` | unknown problem, or an unknown, used, rejected or expired draft ("There is no such AI draft. It may have expired, been rejected, or been lost in a restart. Ask for the edit again.") |
| 409 `no_key`, `no_model` | as for the wizard |
| 409 `deleted` | the problem was deleted ("This problem was deleted and cannot be changed.") |
| 409 `bad_request` | the problem is archived: restore it first |
| 409 `contest_running` | Accept while a contest that holds the problem runs ("A contest that holds this problem is running. Accept after it ends.") |
| 409 `changed` | Accept after the problem changed since the draft ("The problem changed after this draft was made. Ask for the edit again.") |
| 409 `mode_locked` | Accept would change the mode or drop a used language of a function problem |
| 422 `invalid_answer` | the answer cannot be used; `problems` lists why (test data, a changed slug, a file that is not a pack file, a pack parser or field error), at most 20 lines then "And N more."; also when the edited text would exceed 2 MB |
| 429 `busy` | one AI call at a time, or the server holds too many drafts (an organiser keeps 5, the server 32 MB in all) |
| 422 `not_in_pack` | the model says the change cannot be carried by a pack |
| 422 `no_change` | the model changed nothing |
| 502 | a provider failure, with the wizard's codes (`key_refused`, `no_quota`, `rate_limited`, `refused`, `cut_off`, `timeout` and so on) and a fixed sentence |

Accept makes one new revision (note "AI edit: " and the first 80 characters of the instruction), sets origin `ai` and the "ai draft" tag, withdraws the validation and queues Validate; `not_ready` lists what stops Validate from queueing.

### AI prompts (admin and owner, v2.0.2)

The owner edits the rules text of the wizard prompt (`wizard_rules`) and of the prompt for another AI (`pack_rules`); an admin or the owner edits the Preferences box (`preferences`). Rules are data: they are placed in the prompt and never parsed as template source. The fixed security part of the wizard prompt and the generated format-and-limits part of the pack prompt are not editable; `GET` returns them as `fixed`, read-only. Every version is an insert-only row; the newest row of a kind is its active text. All routes need the admin role or above; the kind then decides (owner: the two rules kinds, admin and owner: `preferences`). A student or an organiser gets 403 `forbidden` from the role check. An admin on a rules kind gets 403 `not_allowed` ("You do not have access to this."). Writes carry the cross-site guard of every write route.

| Route | Request | Success |
|---|---|---|
| `GET /api/admin/ai/prompts` | | 200 `{kinds: [PromptKind], server_now}`: all three kinds for the owner, `preferences` only for an admin |
| `PUT /api/admin/ai/prompts/{kind}` | `{body, base_id, dry_run?}` saves; `{restore_of, base_id}` restores; at most 128 KB | 200 `{kind: PromptKind, server_now}`; with `dry_run: true`, 200 `{dry_run: true, previews: [{label, text}]}` and nothing is written |
| `POST /api/admin/ai/prompts/{kind}/reset` | `{base_id}` | 200 `{kind: PromptKind, server_now}` |

`PromptKind`: `{kind, label, can_edit, active: {text, source, version?, file_sha?}, default, default_changed, fixed, history: [Version], limit}`. `source` is `database` (with `version`), `file` (`PODIUM_AI_PROMPT_FILE`, with its `file_sha`) or `built-in`. `Version`: `{id, kind, body, is_reset, default_sha, by, at, default_changed}`; `history` is the newest 30, newest first. `default_changed` is true when the built-in text changed since that version was saved. `base_id` is the id of the newest version of the kind (including reset rows) that the editor loaded, `0` when there was none. The dry run builds the full prompt through the same builder a run uses: for `wizard_rules` the wizard prompt, for `pack_rules` the prompt for another AI, for `preferences` both.

Active text: the newest row unless it is a reset or there is none. Then the wizard rules come from `PODIUM_AI_PROMPT_FILE` when set, else the built-in text; the pack rules come from the built-in text; the preferences are empty. A reset never brings back an older edit; Restore inserts a new row with the old body. A save takes effect on the next wizard run or pack prompt request, needs no restart and never changes a run in progress.

| Status and code | Meaning and copy |
|---|---|
| 409 `stale_version` | `base_id` is not the newest version: "Someone saved a newer version. Reload to see it, then save again." |
| 400 `invalid_prompt` | empty ("The text is empty."), too long ("The rules are longer than 16 KB.", "The preferences are longer than 2,000 characters."), not UTF-8 ("The text is not valid UTF-8."), or a key ("The text looks like a secret key. Remove it."): the body matches a key pattern of `tools/check-secrets.sh` or contains a provider key held in a session's memory |
| 403 `not_allowed` | an admin on a rules kind: "You do not have access to this." |
| 404 `not_found` | unknown kind, or `restore_of` is not a version of that kind |

Each save, restore and reset writes one site audit row (`prompt_saved`, `prompt_restored`, `prompt_reset`) with the version id, the kind and a sha256 of the body, never the text. `GET /api/admin/ai/key` gains `prompt_source` (`database`, `file` or `built-in`) beside `custom_prompt`, which stays for old clients. `GET /api/admin/problems/pack-prompt` now uses the saved pack rules and preferences.

## Workspace, runs and submissions

The workspace is where code is written, run and submitted. Under `/api/workspace/` only organisers reach it, to try a problem as a student would; submissions there count in no contest. Students reach the same shapes under a contest ("Contests: students").

| Route | Request | Success |
|---|---|---|
| `GET /api/workspace/{problem}` (organiser) | | 200 `Workspace` |
| `PUT /api/workspace/{problem}/draft` (organiser) | `{"language":"cpp17","source":"..."}` | 204 |
| `POST /api/workspace/{problem}/run` (organiser) | `{"language","source","input"}`; leave out `input` to run the examples | 202 `Run` |
| `POST /api/workspace/{problem}/submit` (organiser) | `{"language","source","client_key","typed_chars","pasted_chars","focus_losses","fullscreen_exits"}` | 202 `Submission`; 200 with the first submission for a repeated `client_key` |
| `POST /api/workspace/{problem}/events` (organiser) | `{"events":[{"kind":"paste","size":120,"at":1792183192359}]}` | 204 |
| `GET /api/runs/{id}` (student) | | 200 `Run` |
| `GET /api/submissions/{id}` (student) | | 200 `Submission` |

- `{problem}` is a problem id. Run and submission reads are for the author, admins and owners, or organisers who manage that contest. An unlisted organiser with published view access cannot read submissions or source. Outside a contest, staff may read only their own submissions. A missing id, a run asked for on the submissions route (or the reverse), and an unauthorised run or submission all give `404 not_found`, so ids reveal nothing. `GET /api/submissions/{id}` carries `source` for its author or permitted staff; staff opens write a `code_viewed` contest audit row, deduplicated per staff member and student for ten minutes. Similar-code pair views audit both students. Code reads remain in the append-only contest audit log.
- Run, submit and draft bodies may be up to 160 KB: code at most 64 KB and custom input at most 64 KB, both valid UTF-8. `language` is `cpp17`, `java21`, `python3` or `node22`.

### `Workspace`

```json
{ "problem_id": 3, "title": "A plus B", "statement_md": "...", "time_limit_ms": 1000, "memory_limit_mb": 256,
  "languages": [ { "id": "cpp17", "name": "C++17", "time_factor": 1 }, { "id": "java21", "name": "Java 21", "time_factor": 2 },
                 { "id": "python3", "name": "Python 3", "time_factor": 3 }, { "id": "node22", "name": "JavaScript (Node 22)", "time_factor": 2 } ],
  "samples": [ { "idx": 1, "input": "2\n1 2\n", "output": "3\n", "truncated": false } ],
  "starters": { "cpp17": "#include <bits/stdc++.h>\n..." },
  "mode": "whole", "locked_top": {}, "locked_bottom": {},
  "draft": { "language": "cpp17", "source": "...", "updated_at": 1792183192359 },
  "submissions": [], "server_now": 1792183192400 }
```

- `samples` are the examples, each input and output at most 4 KB cut at a whole UTF-8 character (`truncated` says so). An example whose output is not made yet is left out.
- `time_factor` multiplies `time_limit_ms` for that language on the judge, so the editor shows the limit a program really gets.
- `draft` is `null` when nothing was saved. `submissions` is the viewer's newest 20 on this problem, newest first. `starters` is the problem's own starter code by language, from the pinned revision in a contest, `{}` when it has none; a language without one uses the web app's starter.
- For a function problem (v2.0.2), `languages` lists only the languages it offers.
- `mode` (v2.0.2) is `whole` or `function`. For a function problem, `locked_top` and `locked_bottom` hold the locked code of each offered language; both are `{}` for a whole problem. They come from the same copy of the problem the judge uses: the pinned revision in a contest (so after an edit and before "Update students now" a student still sees the pinned top, bottom and languages), the working copy otherwise. A client that does not know these fields still works: it sends whole files, and a file that already starts with the exact locked top or ends with the exact locked bottom has them cut off on Run and Submit, so each is judged once.
- `locked_code` (v2.1.1) is `shown`, `folded` or `hidden`, always present (`shown` outside a contest and for a whole problem). In a contest it is the contest's setting for a student. `folded` sends `locked_top` and `locked_bottom` as usual and the editor opens them folded. `hidden` sends both as `{}`, and the compile and run output the student sees drops lines that quote locked code. Staff (organisers and above) always get the code and `shown`. A page already open keeps what it loaded.

### `Run`

```json
{ "id": 77, "state": "done", "compile_output": "",
  "results": [ { "kind": "sample", "label": "Example 1", "verdict": "AC", "time_ms": 10, "memory_kb": 3120,
                 "output": "3\n", "output_truncated": false, "expected": "3\n", "message": "" } ],
  "time_step_ms": 10, "server_now": 1792183192400 }
```

| Field | Meaning |
|---|---|
| `state` | `queued`, `running`, `done` or `error`; on `error`, `error` holds a sentence |
| `results` | one row per input from the start: every example in order ("Example 1", "Example 2", ...), or one "Your input" (`kind` `sample` or `custom`). `verdict` is `""` until that input has run |
| `verdict` | for an example, the checker's verdict (`AC`, `WA`) or a limit verdict (`TLE`, `MLE`, `RE`, `OLE`); for your own input, `OK` when the program ran without error, otherwise the limit verdict |
| `output`, `output_truncated` | the start of what the program printed, at most 4 KB |
| `stderr` | the end of what the program printed to stderr, at most 4 KB; absent when empty. Runs only: a submission never carries it, since a program could print a hidden input there |
| `expected` | the example's expected output, at most 4 KB; `null` for your own input |
| `message` | the checker's comment on an example |
| `revealed` | present only when an example failed: the first one, with `idx`, `kind`, `label`, `input`, `expected`, `output`, `stderr` and `truncated` |

Times are rounded to 10 ms, or 100 ms for a student in a contest; `time_step_ms` says which, so a 0 reads as "under 5 ms" or "under 50 ms". A run older than 30 days keeps its verdicts but not its inputs or output (`results` is `[]`). Running the examples of a problem without examples is `400 bad_request`.

### `Submission`

```json
{ "id": 80, "problem_id": 3, "language": "cpp17", "state": "done", "verdict": "WA",
  "score": 40, "max_score": 100, "max_time_ms": 20, "max_memory_kb": 3200,
  "created_at": 1792183192359, "judged_at": 1792183195000, "queue_position": null, "compile_output": "",
  "samples": [ { "idx": 1, "verdict": "AC", "time_ms": 10, "memory_kb": 3100 } ],
  "subtasks": [ { "idx": 1, "points": 40, "earned": 40, "verdict": "AC",
                  "tests": [ { "idx": 3, "verdict": "AC", "time_ms": 20, "memory_kb": 3200 } ] },
                { "idx": 2, "points": 60, "earned": 0, "verdict": "WA",
                  "tests": [ { "idx": 5, "verdict": "WA", "time_ms": 10, "memory_kb": 3150 },
                             { "idx": 6, "verdict": "SK", "time_ms": 0, "memory_kb": 0 } ] } ],
  "hidden": false, "time_step_ms": 100, "server_now": 1792183195100 }
```

| Field | Meaning |
|---|---|
| `state` | `queued` (`queue_position` counts from 1), `running`, `done`, or `error` (the judge could not finish, or the checker does not compile; `error` holds the sentence, and the submission is not counted) |
| `verdict` | `""` while judging, then `AC` when every test passed, `CE` when the code did not compile, otherwise the first failing test's verdict in judging order |
| `score` | the points of the subtasks passed in full; while judging, the score so far |
| `subtasks[].verdict` | `AC`, the first failing test's verdict, `SK` when its tests were skipped, `CE`, or `""` while pending |
| test verdicts | `AC`, `WA`, `TLE`, `MLE`, `RE`, `OLE`, `SK` (not run: an earlier test failed), `IE` (the judge never reported it), `""` while pending |
| `hidden` | false; true only as a fail-safe when the server cannot read the submission's contest, and then the submission shows only that it was received |
| `revealed` | practice only, below |

A submission that counts never carries the input, output or checker comment of any test. What a student sees of their own submission is the same on every path (this route, the workspace list, the answer to a submit and the live events); organisers see every figure:

- no memory figure for hidden tests (`memory_kb` 0), `max_memory_kb` rounded up to the next 16 MB, times to 100 ms in a contest and 10 ms elsewhere;
- while judging, per-test verdicts only inside finished blocks (the examples as a whole, each whole subtask), and `max_time_ms` and `max_memory_kb` stay 0 until the end, so polling shows no more than the live stream.

**The revealed hidden test.** A practice submission carries `revealed` for its first failing hidden test, in judging order: `{idx, subtask_idx, input, expected, output, truncated}`, each text at most 4 KB. It is present only when the submission was made in practice after the contest's end (and no other contest that pins the problem is still open, drafts and upcoming ones included) or in the organisers' `/api/workspace/`; a hidden test failed; judging is done; and the viewer is the author or an admin. It is never on a submission that counts, and never in the console feed, the exports, the standings or any event but the author's own. A problem used in a contest with practice therefore has its hidden tests readable one at a time; `docs/AUTHORING.md` says what that means for setters.

**Function problems (v2.0.2).** `source` and the stored code are only the student's part; the judge compiles the composed file (locked top, the student's code, locked bottom), stored as a separate blob that only the job names. `compile_output` of a submission or run, and the `stderr` of a JavaScript run (Node has no compile step), have their line numbers rewritten for every viewer: a line in the student's code counts from its first line in the shape the compiler printed (`main.cpp:3:5`, `Main.java:3`, `File "main.py", line 3`, `main.js:3`), and a line in locked code reads `locked code, line N`, N counted within that block. The server uses the locked top's line count stored with the submission when it was judged, so a later edit of the top does not shift it. Runtime stack traces are not rewritten.

### Submit and run rules

| Rule | Value | Refusal |
|---|---|---|
| Pending submissions | one per user per problem | `429 rate_limited` "Your last submission for this problem is still being judged. Wait for its result." |
| Gap between submits | per user and problem: 5 s when an organiser tries a problem, the contest's `min_gap_s` in a contest | `429 rate_limited` "Submissions are limited to one every 30 seconds. Try again in 12 s." |
| Submissions per problem | the contest's `max_per_problem`; judge failures do not count | `400 bad_request` "You have used all 15 submissions for this problem." |
| Pending runs | one per user | `429 rate_limited` "Your last run is still going. Wait for it to finish." |
| Gap between runs | 2 s per user | `429 rate_limited` |
| Compile that ran out of time | 60 s before the next Run or Submit in the same scope | `429 rate_limited` "Your last program took too long to compile. Try again in N seconds; ..." |
| Drafts | one save per user every 2 s | `429 rate_limited` |
| Code and input | 64 KB each, UTF-8, a known language (in a contest, one it allows) | `400 bad_request` |
| Function problems | the language must be one the problem offers; drafts too | `400 bad_request` "This problem takes C++17 or Python 3." |
| `client_key` | optional, at most 64 characters | `400 bad_request` |
| Problem | tests, examples and subtasks fit together and every test has an expected output | `409 not_ready` with `problems` |

- `client_key` is a random value the browser makes per press of Submit and reuses on a retry. Keys are per user, problem and contest. The same key again returns the first submission with `200` and counts nothing, so a retry after a timeout never trips the rate limit.
- v1.3 (U13): creating a contest, a problem, an announcement or a question takes the same optional `client_key` (at most 64 characters, else `400 bad_request` on `client_key`). The browser makes one per form and keeps it across a retry. Keys are per person (and per contest for announcements and questions); a repeat answers `201` with what the first request made and sends no event again. The key is never shown in any answer, revision or pack.
- `typed_chars`, `pasted_chars`, `focus_losses` and `fullscreen_exits` are the editor's counts since the last submission, clamped to 0 to 10,000,000. They never block a submit.
- The server stores with each submission an HMAC of the client's address and user agent, keyed by `PODIUM_SESSION_SECRET`, so it cannot be reversed by trying campus addresses.

### Editor events

`POST .../events` records what the editor saw: `kind` is `paste` (with `size`, the pasted length), `blur` or `focus` (window focus lost and back), or `fullscreen_exit` (in a contest with full screen on). Never keystrokes or text. At most 100 events per request and one request per user every 5 s; at most 5,000 events per user and problem, beyond which new ones are dropped. `at` is the browser's estimate of server time; the server keeps it when it lies in the last 10 minutes and uses its own clock otherwise.

| Status | When |
|---|---|
| 204 | stored; also when the cap is reached, and in a contest outside the student's own time, when nothing is recorded |
| 400 `bad_request` | an unknown `kind`, or more than 100 events |
| 404 `not_found` | no such problem |
| 429 `rate_limited` | more than one batch per user in 5 s |

## Live updates

### `GET /api/events` (student)

A `text/event-stream` for the signed-in user, read with `EventSource`; `Cache-Control: no-store` and `X-Accel-Buffering: no`. Optional `?device=<id>`, a random id of 1 to 64 letters and digits the browser keeps: on a phone or tablet it tells two devices of one model apart for the second-session signal; a desktop is told apart by its address and ignores it.

| Event | Data | When |
|---|---|---|
| `clock` | `{"server_now":1792183192400}` | on connecting, then every 25 s (it also keeps proxies from closing an idle stream) |
| `submission` | a `Submission` | one of the user's submissions changed in a way the user can see |
| `run` | a `Run` | one of the user's runs changed |
| `standings` | `{"contest","contest_id","version"}` | a contest's board changed and the new one is ready (at most about once every 2 s per contest); fetch it again |
| `announcement` | `{"contest","contest_id","id","body_md"}` | an organiser posted an announcement |
| `statement` | `{"contest","contest_id","label","revision_id","statement_changed","pinned_at"}` | an organiser moved a problem of a published contest to a newer revision ("Update students now"); fetch the contest again |
| `clarification` | `{"contest","contest_id","id"}` | a question was answered (to the asker, or everyone when public) or asked (to organisers) |
| `contest` | `{"contest","contest_id","ends_at"}` | the end moved: the whole contest was extended, or this student got extra time (`ends_at` is then their own) |
| `seb_waiver` | `{"contest","contest_id","scope":"contest","turned_off":true}` or `{"contest","contest_id","scope":"student","browser_mode":true}` (organiser copy also includes `"user_id"`) | staff turned Safe Exam Browser off or back on for everyone (sent to participants and organisers via `PublishMany`), or switched one student to or from browser mode (sent to the student via `Publish` and to organisers via `PublishMany`). Never carries staff reasons or secrets |
| `seb_reconnect` | `{"contest","contest_id","user_id","left","blocked"}` | a student used the last reconnect (`blocked` false) or tried to relaunch with none left (`blocked` true); sent to listed organisers, admins and owners via `PublishMany`, never to students. Carries no secret |
| `seb_flag` | `{"contest","contest_id","flag_id","kind","state"}` (with `"user_id"` when tied to a student) | a Safe Exam Browser flag (`seb_not_in_seb`, `seb_environment`, `seb_second_login`, or `seb_relaunch_no_pin`) was recorded; sent to listed organisers, admins and owners only via `PublishMany`, never to students |
| `wizard` | a `Wizard` | an AI wizard run of this organiser ended |
| `input_generation` | an `InputGeneration` | a generate inputs job this organiser queued changed |
| `battle_room` | `{"room": Room, "table": [LiveRow]}` | a battle room changed (join, leave, start, give up, end, finalise, a Submit queued or judged). Sent only to the room's current players, never to a player who left until they rejoin, at most once per second per room and always after the last change. `room` is the same `Room` as `GET /api/battles/rooms/{code}` for this player, so students see battle names. `table` lists every player (at most 15) with `name`, `left`, `gave_up` and, per problem, `{position, solved, solve_ms, wrong, pending}`. It never carries code, verdict details or test data. Fetch the room again after a reconnect |
| `replaced` | `{}` | sent just before the server closes this stream because the user opened a fifth one; do not reconnect |

```
event: clock
data: {"server_now":1792183192400}
```

- Events for one run or submission arrive in order, and only when something visible changed: for an organiser each test, for a student the examples finishing and each whole subtask finishing.
- Manager-only contest events go to listed organisers, admins and owners with a stream open. Public contest events also go to unlisted organisers and students of a published contest (for an invite-only contest, invited students only). The live membership and account state are read when each event is sent.
- On every `clock` tick the server checks the session again; a stream whose session ended is closed.
- Each user may hold 4 streams; a fifth replaces the oldest, which gets `replaced`. The web app shares one stream between the pages of a tab.
- During a contest, a student opening a stream from another browser or machine while one is open is recorded for the organisers as a second session. A phone or tablet that changes network stays the same device. Nothing is shown to the student.
- The server holds at most 5,000 streams; beyond that `503 stream_limit` with `Retry-After: 30`, and the page polls. A stream 16 events behind, or that does not accept a write within 10 s, is closed and the browser reconnects. `501 unsupported` when the server cannot stream.

## Contests: students

Every route needs a signed-in user. A published, unarchived contest is open to students who can sign in; invite-only contests further restrict participation. Listed organisers, admins and owners manage a contest. An unlisted organiser can read a published contest page, statements, the student standings variant, announcements, public clarifications and public contest events. Other contest reads and writes return `404 not_found`. Students cannot open organiser routes. Every answer carries `server_now`.

| Route | Request | Success |
|---|---|---|
| `GET /api/contests` | | 200 `{live:[ContestSummary], upcoming:[...], past:[...], server_now}`; published contests visible to an unlisted organiser appear here too |
| `GET /api/contests/{slug}` | | 200 `Contest` (includes `my_exam: {exits, allowed, ended, finished?, exempt}` for a student who started an exam-mode contest) |
| `POST /api/contests/{slug}/start` | `{"accept_honour":true}` | 200 `Contest` |
| `GET /api/contests/{slug}/problems/{label}` | | 200 contest `Workspace` |
| `PUT /api/contests/{slug}/problems/{label}/draft` | as the workspace | 204 |
| `POST /api/contests/{slug}/problems/{label}/run` | as the workspace | 202 `Run` |
| `POST /api/contests/{slug}/problems/{label}/submit` | as the workspace | 202 `Submission`; 200 for a repeated `client_key` |
| `POST /api/contests/{slug}/problems/{label}/events` | as the workspace | 204 |
| `POST /api/contests/{slug}/exam/exit` | `{"client_id","window_id","client_at"}` | 200 `{exits, allowed, ended}`; 422 `bad_exit` without ids. A repeated `client_id` is counted once; one attempt stores at most 500 exits; an exit is ignored (counts only) when exam mode is off, the attempt is not open, or `window_id` is not the current window. Time is the server's; `client_at` is stored for information. Not rate limited. When the count passes `allowed` and the contest ends attempts (and the student is not exempt) the attempt ends and `ended` is true |
| `POST /api/contests/{slug}/exam/finish` | | 200 `{ended: true, finished: true}`; 403 `banned` when banned; 404 when not a participant or not started; 409 `not_exam` when exam mode is off. Permanently ends the student's own exam attempt (setting `ended_early_at` and `finished_at`), writes an `exam_finished` audit row, blocks further submissions, shows `finished` on the staff Exam page, and unlocks plain Safe Exam Browser exit (`GET`/`POST .../seb/exit`). Idempotent if already ended; staff can still reopen via `let-back` |
| `POST /api/contests/{slug}/exam/sign` | `{"kind","window_id"}` | 204; 422 `bad_sign` for a kind other than `devtools_key` or a missing id (`window_take_over` is written only by the server on a take over). Stored only for an open exam attempt and the current window, at most one a second per student; a sign from another window does not use up that second; never ends an attempt |
| `POST /api/contests/{slug}/exam/flag` | `{"kind","client_id","window_id","page_w","page_h","screen_w","screen_h","client_at"}` | 204; 422 `bad_flag` when `kind` is not in the allowed flag kinds (`side_panel`), `client_id` or `window_id` is empty or over 64 bytes, or any dimension is outside 0 to 100000; 404 when the caller is not a participant. Ignored with 204 (nothing stored) when exam mode is off, `panel_mode` is `off`, the student is exempt, the attempt is not open or has ended, `window_id` is not the current window, the student already has 5 stored flags in the contest, or a newer flag was stored within the last 10 s (a retry of an existing `client_id` is idempotent and never overwrites a review). Time `at` is server Unix ms; `client_at` is informational. Never counts an exit or ends an attempt |
| `POST /api/contests/{slug}/exam/window` | `{"window_id","take_over"}` | 200 `{current: true}`; 403 `banned` when banned; 403 `contest_over` when the attempt or contest has ended; 409 `other_window` when another window is current and `take_over` is false; 422 `bad_window` without an id. The first claim, or the current window claiming again, changes nothing. A take over by the attempt's own student stores a `window_take_over` sign and an `exam_window_taken` audit row. Not an event stream call, so a reconnect never takes over |
| Run and Submit in an exam-mode contest | header `X-Exam-Window: <window id>` | 409 `other_window` when the header is missing or is not the current window, checked inside the transaction. Applies to exempt students too; practice after the contest and organisers are not checked |
| `GET /api/contests/{slug}/standings` | `?as=student` for an organiser | 200 `Standings`: a student gets the board for their state; an organiser the full board, or with `?as=student` the board students get now |
| `POST /api/contests/{slug}/clarifications` | `{"problem_label":"A" or null,"question":"...","client_key"}` | 201 `{clarification, server_now}`; a repeated `client_key` (v1.3) answers with the first question and tells nobody again |

### `ContestSummary` and `Contest`

```json
{ "slug": "week-6", "title": "Week 6", "starts_at": 1792310400000, "ends_at": 1792317600000,
  "problem_count": 3, "state": "live", "my_score": 140,
  "my_window": { "started_at": 1792310400000, "ends_at": 1792317600000 } }
```

| Field | Meaning |
|---|---|
| `ends_at` | when the contest closes for everyone: its end plus any contest-wide extension |
| `state` | for this student: `upcoming`, `live`, `frozen` (during the freeze), `ended`, or `practice` (ended, practice open). Extra time keeps it `live` for them |
| `my_score` | their total from their own submissions, never frozen; `null` before they accept the rules |
| `my_window` | their own time: the contest's start to its close plus their extra time |
| `ban` | only when a live ban stops this student: `{scope, until}`, `until` in Unix ms or `null`. The reason is never sent |

`Contest` adds:

```json
{ "id": 4, "description_md": "...", "honour_text": "This contest counts. ...", "accepted": true, "organiser": false,
  "organised_by": ["Priya Sharma", "Ravi Kumar"], "contact_email": "week6@college.edu",
  "rules": { "min_gap_s": 30, "max_per_problem": 15, "unlimited_submissions": false, "languages": ["cpp17", "python3"], "freeze_minutes": 30,
             "practice_after_end": true, "full_screen": false, "count_focus": false, "block_paste": false, "block_copy": false },
  "problems": [ { "label": "A", "title": "A plus B", "my_score": 40, "max_score": 100, "my_submission_count": 3, "revision_id": 14 } ],
  "announcements": [ { "id": 3, "body_md": "...", "created_at": 1792311000000 } ],
  "my_clarifications": [], "public_clarifications": [], "editorial_md": null, "server_now": 1792311000000 }
```

- `id` is the contest id, sent to every viewer (v2.2.0; before, organisers only). The browser keys its copy of each draft by it (`contest:<id>:<label>`), so a new contest on a reused slug never opens with an old contest's code.
- `panel_mode` (v2.2.7, `off`, `flag`, or `cover`) is sent whenever `exam_mode` is true, including before the student accepts the honour code so the exam rules screen can describe the side panel check. `flag_policy` is never sent to students.
- `seb_required` (v3.0.0, omitted when false) is true when the contest requires Safe Exam Browser. `seb_waived` (omitted when false) is true for a student allowed to use a normal browser because staff turned SEB off for everyone or set browser mode for them. Secrets (`seb_master_code`, `seb_quit_path`) never appear in contest JSON or exports.
- `problems` is empty until the student has accepted the rules and the contest has started; after their time is over it lists the problems again. `revision_id` is the pinned revision students are served.
- `rules` carries the four exam options and `unlimited_submissions`. When unlimited submissions is on, there is no per-problem cap and the wait applies across all problems.
- `honour_text` is the contest's own honour code, or the default.
- `organised_by` names the contest's listed organisers who are still enabled staff, in the order they were added (the creator first), each by name. Staff (who see the page as Student view) get the account email for an organiser with no name; students never do, and an organiser with no name is left out of their list, so it can be empty. The page shows it below the start button.
- `graded` (v2.2.0) is true when the contest's results earn contest points. Students see it before they start, so the page can say so ("Points appear when the contest is over for everyone and results are shown"). Taking part means at least one Submit outside practice; Run and practice do not count.
- `contact_email` is the contest's own contact address, typed by its organisers, or `""`. The page shows "Questions about this contest? Email ..." under the Organisers line, and nothing when it is empty. The student contest header, the ended page and the closed-problem screen show it too. It is never an account email unless an organiser typed it. A student who cannot see the contest gets the same 404 as for a missing one, with no contact.
- `my_submission_count` counts the student's submissions as they are made, practice and judge failures excluded.
- `editorial_md` is set only when the editorial is published and every student's time is over.
- `Clarification`: `{id, problem_label, question, answer, public, created_at, answered_at}`. Students never see who asked a public question.

### Safe Exam Browser sign-in (v3.0.0)

| Route | Body | Result |
|---|---|---|
| `GET /api/contests/{slug}/seb/exit` | exam session | 200 `{"plain","secrets_gone"}`: `plain` is true after Finish exam, at time up, contest over or an ended attempt (V300-66, V300-91, V300-97) |
| `POST /api/contests/{slug}/seb/exit` | exam session | No body required. 200 `{"quit_url","plain":true}` after Finish exam, at time up, contest over or an ended attempt; `403 exam_not_over` while the exam is still running; `409 seb_secret_cleared` once secrets are cleared. The quit URL appears in no other student response (V300-90, V300-91, V300-97) |
| `POST /api/contests/{slug}/seb/run-password` | `{"password"}` 8 to 128 characters | 201 `{"made_at","file_token","file_token_expires_at"}`; a signed-in student who may sit the contest makes a run password for one Safe Exam Browser sign-in. A new one replaces any unused one. `429 run_password_limit` with `Retry-After` past 5 an hour; `409 not_seb` when the contest does not require SEB |
| `GET /api/contests/{slug}/seb/run` | | 200 `{"run":{"made_at","file_token","file_token_expires_at","file_used?","file_expired?"} or null,"reconnects_used","reconnect_limit","signed_in"}`: the student's unused run (never the password), whether its one-use file link was used or expired, whether the student has signed in to SEB before, and their reconnect counts |
| `GET`, `HEAD /seb/{slug}/file/{token}/contest.seb` | the file token in the path | The student's one-use contest file, linked as `sebs://` from the run password panel (V300-77). Rate limited per network address (`429 rate_limited` before database work). The token lasts 10 minutes. HEAD checks the token and never uses it; only a GET that serves the file uses it (V300-80). `200 application/seb`, `403` for an actively banned student, `410` for a used, expired or cleared-secrets token, `404` for an unknown token or unpublished/archived contest, and a refused request never uses a token. No user agent check: requests for a known token write method, outcome and user agent to `seb_file_fetches` (failed outcomes capped per student and per contest) and raise no flag (V300-81) |
| `GET /seb/{slug}/login` | | The sign-in page. Served by the web app only to a request with a `SEB/` user agent token; any other browser gets a plain page saying to use the contest page and raises a `seb_not_in_seb` flag. A wrong or missing Config Key still gets the page and a flag (V300-71) |
| `POST /api/seb/{slug}/login` | `{"email","password"}` | 200 `{"contest"}` and a session cookie limited to this contest. Every wrong email, password, used or replaced run password reads the same: `401 login_failed`. Repeated failures for one email wait 0, 0, 2, 5, 10, 30 s (`429 login_wait` with `retry_after_s`); too many sign-ins at once give `429 busy`; a request without a `SEB/` token gets `403 not_in_seb` |

`POST /api/seb/{slug}/login` also answers `403 reconnects_used` "You have used all your reconnects. Ask room staff." when the student's relaunch has no reconnects left; the run password stays unused, so it works once staff give one more. A relaunch with a new run password during the exam uses one reconnect, except when the old session was last seen before the server process started (V300-85). A Wi-Fi drop, a failed quit navigation and a first sign-in cost nothing.

A contest-scoped session reaches only `GET /api/me`, `GET /api/events`, `POST /api/auth/logout`, its own contest's student exam routes (including `GET /api/contests/{slug}`, standings, clarifications, and `GET`/`POST .../seb/exit`, but not `.../seb/run-password` or `.../seb/run`), and `GET /api/submissions/{id}` and `GET /api/runs/{id}` for the student's own rows in that contest. Anything else answers `403 scoped_session`. Signing in again from another device ends the old session and raises a `seb_second_login` flag when the old one was live in the last 60 s. Signing in again after the old session's stream stopped for more than 75 s raises `seb_relaunch_no_pin` with the time heartbeats stopped and uses one reconnect unless the old session was last seen before the server process started (V300-85, V300-90).


### Start

`POST .../start` records acceptance of the honour code; pressing it again changes nothing. Refusals are `400 bad_request` with `fields.accept_honour`: not accepted ("Read the rules and agree to them to start."), "The contest has not started yet.", or "The contest has ended."

### Contest workspace

The `Workspace` plus `{label, contest, window, can_submit, practice, refusal, revision_id}`.

- The title, statement, limits and examples are those of the revision the contest pins, never the problem's working copy, so an organiser's edit reaches students only through "Update students now". `languages` lists only the contest's languages.
- Submissions count while the student's own time is open. After it they are practice (judged at a lower priority, never on the board) when the contest allows practice and every student's time is over; otherwise run and submit are refused.
- `can_submit` and `refusal` say whether run and submit work now, and why not. An organiser can always run and submit, with a 5 s gap and the student view of the results.

| Refusal | When |
|---|---|
| `403 not_started` "The contest has not started yet. The contest page shows when it starts." | before the start (also for reading the problem) |
| `403 not_started` "Accept the rules on the contest page to start." | after the start, rules not accepted (also for reading the problem) |
| `403 seb_required` "This contest runs in Safe Exam Browser." | the contest requires Safe Exam Browser and the student has neither an open Turn off SEB or browser mode waiver nor a contest-scoped SEB exam session (applies to `POST .../start`, problem workspace, draft, run, submit, events, and exam routes; managers and ended/practice attempts pass) |
| `403 contest_over` "The contest has ended." | the student's time is over and practice is off |
| `403 contest_over` "Your time is up. Practice opens when every student's time is up." | the student's time is over, but others still have extra time |
| `409 not_ready` | the problem changed since it was added to the contest; an organiser validates it and adds it again |
| `409 practice_changed` "This problem was changed after the contest ended, so practice for it is closed here." (v2.0.2) | practice after the end, for a student, on a problem whose newest revision differs from the pin; `can_submit` is false. Organisers update the pin with "Update students now" |
| `409 deleted` "This problem was deleted. Your earlier submissions are still listed." (v2.0.2) | Run, Submit and rejudge on a deleted problem; `can_submit` is false and the pinned statement still reads |
| `429 rate_limited`, `400 bad_request` | the submit rules above |

### `Standings`

```json
{ "variant": "frozen", "version": 12, "frozen_at": 1792315800000, "final": false, "judging_remaining": 0,
  "labels": ["A", "B"],
  "rows": [ { "rank": 1, "user_id": 7, "name": "Asha R", "total": 140, "last_improvement_s": 2400,
              "cells": [ { "label": "A", "score": 100, "max": 100, "pending": 0, "tried": true },
                         { "label": "B", "score": 40, "max": 100, "pending": 1, "tried": true } ] } ],
  "me": 7, "server_now": 1792316000000 }
```

- Rank by `total`, then by `last_improvement_s` (seconds from the start to when the student reached their total); equal totals and times share a rank.
- `pending` counts submissions made after the freeze that the frozen board does not show yet.
- `name` is the account name, else "Student {id}"; never an email on a student's board. A student excluded by a similar-code decision is not on the board.
- `final` is true on the full board once every student's time is over and nothing waits for the judge.
- A student gets the full board until the freeze, then the frozen board until every student's time is over and, with `hold_reveal`, until an organiser reveals; then the full board. In the frozen student response, `judging_remaining` is always `0`; the live count remains on the organiser board.

### Clarifications

At most 5 unanswered questions per student per contest and 2,000 characters each (`400` with `fields.question`); `problem_label` must be a label of the contest or null (`fields.problem_label`). Questions close when the student's time is over, unless practice is open (`403 contest_over`).

## Contests: organisers

Every route here needs the organiser role and manage access to the contest. Listed organisers, admins and owners manage it; an unlisted organiser gets `404 not_found`. The contest list includes only contests the caller manages. A student gets `403 forbidden` before any contest is read. An `{id}` that is not a contest is `404 not_found`, and every id in a URL or body (a submission, a question, a label) is checked against the contest in the URL. Every change that can affect results writes a row to the contest's audit log in the same transaction.

| Route | Request | Success |
|---|---|---|
| `GET /api/admin/contests` | `?archived=1` to include archived contests | 200 `{contests:[AdminContest], server_now}`; only contests the caller manages are listed; rows leave out `extensions` and `queue` and send `unanswered` as 0 |
| `POST /api/admin/contests` | `ContestEdit` and `client_key` | 201 `AdminContest`, unpublished; a repeated `client_key` (v1.3) answers with the contest the first request made |
| `GET /api/admin/contests/{id}` | | 200 `AdminContest` |
| `GET /api/admin/contests/{id}/organisers` | | 200 `{organisers:[{user_id,email,name,role,added_at}], can_edit, server_now}`; `can_edit` is true for the contest's creator, admins and the owner |
| `GET /api/admin/contests/{id}/organisers/candidates` | read-rate-limited | 200 `{candidates:[{user_id,email,name,role}]}`: enabled organisers, admins and owners not yet listed on the contest, by email without case. Limited to the contest's creator, admins and the owner (`403 forbidden` for other listed organisers; `404` for unlisted) |
| `POST /api/admin/contests/{id}/organisers` | `{"email":"person@example.edu"}`; resolves listed addresses with the same Gmail dot matching as sign-in; only enabled organiser, admin or owner accounts qualify | 200 organiser row; an existing member is left unchanged. Limited to the contest's creator, admins and the owner (`403 forbidden` for other listed organisers) |
| `DELETE /api/admin/contests/{id}/organisers/{user}` | | 204; removing membership takes effect on the next request. Adding and removing write `organiser_added` and `organiser_removed` audit rows `{user_id, email}`. Limited to the contest's creator, admins and the owner (`403 forbidden` for other listed organisers) |
| `GET /api/admin/contests/{id}/invites` | | 200 `{audience, invites:[{user_id,name,email,invited_at}], locked, server_now}`; `locked` is true while removing invites is refused (from the start until the final close, extra time included) |
| `GET /api/admin/contests/{id}/invites/candidates` | read-rate-limited | 200 `{candidates:[{user_id,name,email,invited}]}`: every enabled student on the sign-in list, never staff or disabled people; the picker filters on the client |
| `POST /api/admin/contests/{id}/invites` | `{"user_ids":[7,8]}`, at most 500 | 200 `{added}`; ids that are not enabled students are skipped; an `invites_added` audit row `{count}`. Allowed at any time, including after the start |
| `POST /api/admin/contests/{id}/invites/paste` | `{"text":"one address per line","dry_run":true}`, at most 500 lines | 200 `{added:[email], already_invited:[email], unmatched:[{line, reason}]}`; addresses match the sign-in list's Gmail-aware rule; every unmatched line has the reason "Not a student on the sign-in list" (staff, disabled and unknown read the same). A dry run writes nothing; otherwise the matches are invited with one `invites_added` row `{count, pasted:true}` |
| `DELETE /api/admin/contests/{id}/invites/{user}` | | 204 and an `invite_removed` row `{user_id}`; from the start until the final close `409 invites_locked` "Invites cannot be removed while the contest runs." |
| `PUT /api/admin/contests/{id}` | `ContestEdit`; fields left out keep their value | 200 `AdminContest` |
| `DELETE /api/admin/contests/{id}` | | 204: archived, nothing deleted. The slug is freed as for a problem: `slug` becomes `<slug>-archived-<id>` and the original moves to `archived_slug`, so a new contest can use the address. Archiving an archived contest changes nothing |
| `POST /api/admin/contests/{id}/restore` | `{"slug":""}` (the body may be left out) | 200 `AdminContest`, no longer archived, with a `restore` audit row `{slug}`. Slug rules and the 409 `conflict` with `suggested_slug` are as for a problem (the message says "Another contest now uses week-3. Choose a new slug."). Restoring a contest that is not archived changes nothing |
| `POST /api/admin/contests/{id}/clone` | `{title, starts_at, ends_at}` (`title` empty keeps the old one; `slug` is accepted and ignored) | 201 `AdminContest`: settings (the audience among them), problems, organisers and invites copied atomically; the cloner is added, extensions and editorial are not copied |
| `PUT /api/admin/contests/{id}/problems` | Either the bare list `[{"problem_id":3,"label":"A","ai_reason":"..."}]` (an old tab: no check) or `{"problems":[...same rows...],"loaded_problem_ids":[3,5]}`, the ids of the list the editor last loaded or saved (`[]` for an empty contest) | 200 `AdminContest` (rules below). With `loaded_problem_ids`, a problem in the contest that is not in it was added since, and the save is 409 `problems_changed`: "Problems were added to this contest after you opened it. Reload to see them, then make your change again." Nothing is changed. A tab that still lists a problem another tab removed puts it back without a refusal |
| `POST /api/admin/contests/{id}/problems/add` | `{"problem_ids":[1,2]}`, at most 26 (more is 400 `too_many_problems`) | 200 `{"added":[{"problem_id":1,"label":"C"}],"refused":[{"problem_id":2,"reason":"not_validated"}]}`, also when everything is refused. Each added problem gets the first unused single letter from A to Z, the next position and its current revision; existing rows are not touched. `reason` is one of `already_added` (a repeated id too), `limit` (26 rows), `not_found` (an archived problem too), `deleted`, `being_checked`, `not_validated`, `ai_draft`, `needs_ai_reason`. One `problems` audit row when anything was added. A contest the person cannot manage is the usual 404; a student gets 403 |
| `PUT /api/admin/contests/{id}/problems/{label}/revision` | `{"revision_id":14,"confirm_ended":true}`; `confirm_ended` is optional and false when left out | 200 `{contest: AdminContest, announcement_md, statement_changed, rejudge_needed, server_now}`: "Update students now". Once every window is over (the close plus the longest personal extension) and the update would change the pinned points, 409 `ended_scores_change` unless `confirm_ended` is true (below) |
| `PUT /api/admin/contests/{id}/extensions/{user}` | `{"minutes":15,"reason":"..."}`, 0 to 1440; 0 removes | 200 `AdminContest`; the student gets a `contest` event |
| `GET /api/admin/contests/{id}/exam` | | 200 `{"exam_mode","limit","on_limit","panel_mode","flag_policy","max_flags","seb_required","seb_turned_off","seb_turned_off_reason","seb_turned_off_at","seb_settings_version","students":[{"user_id","name","email","state","exits","allowed","last_exit_at","signs","ended","ended_at","exempt","seb_browser_mode"}]}`; `state` is `not_started`, `in`, `ended_early`, `banned`, or `finished`; `exits` counts since the last reset, times are Unix ms, 0 when none |
| `POST /api/admin/contests/{id}/exam/{user}/let-back` | `{"reason","extra_minutes","exits"}`, `extra_minutes` 0 to 240, `exits` 0 to 20 (optional, default 1) | 204; the student gets a contest event with `exam_let_back` so the ended screen refreshes; clears the early end, restarts the count and sets `exits` allowed; extra minutes add to the personal extension; `400 bad_request` with `fields.exits` or `fields.extra_minutes`; `409 not_ended` when the attempt has not ended |
| `PUT /api/admin/contests/{id}/exam/{user}/allowance` | `{"exits","reason"}`, `exits` from exits already used to 20 | 204; updates `exit_allowance` without clearing exits already used and pushes a `contest` event to the student; `400 bad_request` with `fields.exits` when below used or above 20; `404 not_found` when the student has no attempt; `409 exam_ended` when the attempt has ended; `409 exam_exempt` when the student is exempt from full screen |
| `POST /api/admin/contests/{id}/exam/{user}/reset-exits` | `{"reason"}` | 204; restarts the count and restores the contest limit |
| `PUT /api/admin/contests/{id}/exam/{user}/exempt` | `{"exempt","reason"}` | 204; exemption covers full screen and side panel checks (not unselectable statement text) |
| `PUT /api/admin/contests/{id}/exam/on-limit` | `{"on_limit":"end" or "record","reason"}` | 204; may change at any time |
| `GET /api/admin/contests/{id}/exam/flags` | | 200 `{"flags":[ExamFlag],"total":n}`: every pending flag and the newest 200 reviewed flags (`total` counts all stored flags of the contest), ordered pending first then `at` descending. Each row holds `id`, `user_id`, `name`, `email`, `kind`, `page_w`, `page_h`, `screen_w`, `screen_h`, `at`, `client_at`, `state` (`pending`, `approved`, `declined`), `auto`, `reviewed_by`, `reviewer_name`, `reviewer_email`, `reviewed_at`, `reason` |
| `POST /api/admin/contests/{id}/exam/flags/{flag}/review` | `{"state":"approved" or "declined","reason"}` | 200 updated `ExamFlag`; organiser of this contest, admin or owner. Only transitions `state = 'pending'` rows (human or automatic reviewed rows return `409 already_reviewed`). `422 bad_flag` on invalid state; `400 bad_request` on reason outside 10 to 500 characters; `404 not_found` when the flag does not belong to this contest |
| `PUT /api/admin/contests/{id}/exam/flags/{flag}/edit` | `{"state":"approved" or "declined","reason"}` | 200 updated `ExamFlag`; admin or owner only (organisers get `403`). Replaces the review on any reviewed row (`auto = 0` or `auto = 1`), setting `auto = 0`. `409 not_reviewed` when the flag is still `pending`; `422 bad_flag` on invalid state; `404 not_found` when the flag is not in this contest |
| `PUT /api/admin/contests/{id}/exam/panel-mode` | `{"panel_mode":"off" or "flag" or "cover","reason"}` | 204; updates `panel_mode` live, writes an `exam_panel_mode` audit row and publishes a `contest` SSE event to participants; `409 not_exam` on a non-exam contest |
| `GET /api/admin/contests/{id}/seb` | | 200 `{"seb_required","turned_off","turned_off_reason","turned_off_at","settings_version","waivers":[{"id","user_id","name","email","granted_by","granted_at","reason"}],"runs":[{"user_id","name","email","made_at","used_at","ended_at","has_password","key_unverified","seb_version","live","last_seen_at","login_wait_s","reconnects_used","reconnect_limit"}],"key_unverified","flags":[{"id","user_id","name","email","kind","detail","created_at","state",...}],"outside_seb","master_confirmed_at","master_confirmed_by"}`. `live`, `last_seen_at` and `login_wait_s` come from server memory: a restart forgets them. `outside_seb` counts sign-in page requests from a browser that is not SEB. `master_confirmed_at` and `master_confirmed_by` reflect the latest `seb_master_confirmed` audit row |
| `PUT /api/admin/contests/{id}/seb/turn-off` | `{"off":true or false,"reason"}` | 204; turns Safe Exam Browser off for everyone (`seb_waivers` row with `user_id` NULL) or back on (ends the waiver and increments `seb_settings_version`), writes a `seb_turn_off` audit row and publishes a `seb_waiver` SSE event to participants and organisers; `409 not_seb` when `seb_required` is false |
| `PUT /api/admin/contests/{id}/seb/{user}/browser-mode` | `{"browser_mode":true or false,"reason"}` | 204; switches one student to or from browser mode (`seb_waivers` row for that user), writes a `seb_browser_mode` audit row, publishes `seb_waiver` to the student (`Publish`) and to organisers (`PublishMany`); works even before the student starts the contest (`404 not_found` only when no such user exists); `409 not_seb` when `seb_required` is false |
| `PUT /api/admin/contests/{id}/seb/master-code` | `{"master_code":"..."}` | 204: sets a custom contest master code before the first contest file download or student file fetch (at least 10 characters from A to Z and 2 to 9 excluding 0, 1, I and O; hyphens optional and excluded from the 10-character count; at most 64 bytes total), writing a `seb_master_set` audit row without the code; `400 bad_request` (`fields.master_code`) on invalid length or characters; `409 seb_master_frozen` once frozen; `409 not_seb`; `409 seb_secret_cleared` |
| `GET /api/admin/contests/{id}/seb/file` | | 200 `application/seb` attachment `{slug}.seb`: the contest file, built from the current settings, for staff to share with a student whose Safe Exam Browser link does nothing (V300-77). Freezes the master code on the first organiser download (as does the first student file fetch), writes a `seb_file_download` audit row every time; `409` after end time plus 5 minutes (works again after an extension); students get 403 and unrelated organisers 404. Students never get a file route |
| `POST /api/admin/contests/{id}/seb/{user}/run-password/reveal` | | 200 `{"password","visible_for_s"}`: shows a student's unused run password to staff of the contest so they can read it out, writes a `seb_run_password_reveal` audit row; `404` when the student has no unused run password |
| `POST /api/admin/contests/{id}/seb/{user}/reconnects/raise` | | 200 `{"reconnect_limit"}`: gives one student one more reconnect (limit plus 1, at most 20), writes a `seb_reconnect_raise` audit row with the old and new limit; `404 no_seb_student` when the student never signed in to Safe Exam Browser; `409 reconnect_limit_max` |
| `POST /api/admin/contests/{id}/seb/sheet` | | 200 `{"title","slug","master_code","starts_at","ends_at","reconnect_limit"}` with `Cache-Control: no-store`: the data of the printable organiser sheet at `/admin/contests/{id}/seb-sheet`. Organiser only, and the only route that returns `master_code`; writes a `seb_sheet_open` audit row without the code; `409 not_seb`, `409 seb_secret_cleared` |
| `POST /api/admin/contests/{id}/seb/checklist` | | 200 `{"confirmed_at","confirmed_by"}`: organiser-only and contest-scoped one-click confirmation that staff have the master code before the SEB contest starts; writes a `seb_master_confirmed` audit row without the code; `409 not_seb` when `seb_required` is false |
| `POST /api/admin/contests/{id}/seb/flags/{flag}/review` | `{"state":"approved" or "declined","reason"}` | 204; first review of a pending SEB flag, written as an `exam_flag_reviewed` audit row like exam flags; `409 already_reviewed` when it was reviewed already; reason 10 to 500 characters |
| `POST /api/admin/contests/{id}/extend` | `{"minutes":10}`, 1 to 240, added to earlier extensions | 200 `AdminContest`; everyone gets a `contest` event |
| `POST /api/admin/contests/{id}/pause` | | 200 `AdminContest` |
| `POST /api/admin/contests/{id}/resume` | | 200 `AdminContest` |
| `GET /api/admin/contests/{id}/submissions` | `?problem=A&user=7&verdict=WA&page=1` | 200 `{submissions:[FeedRow], page, has_more, server_now}` |
| `POST /api/admin/contests/{id}/rejudge` | `{"problem_label":"A"}` or `{"submission_id":80}` | 202 `{queued, revisions:[{label, revision_id, rev}], server_now}` |
| `GET /api/admin/contests/{id}/announcements` | | 200 `{announcements, server_now}` |
| `POST /api/admin/contests/{id}/announcements` | `{"body_md":"...","client_key"}`, at most 4,000 characters | 201 `Announcement` `{id, body_md, created_at}`; a repeated `client_key` (v1.3) answers with the first announcement and sends nothing again |
| `GET /api/admin/contests/{id}/clarifications` | | 200 `{clarifications, server_now}`, each with `asked_by {user_id, email, name}` |
| `PUT /api/admin/contests/{id}/clarifications/{cid}` | `{"answer":"...","public":false}`, at most 4,000 characters | 200 `Clarification` |
| `GET /api/admin/contests/{id}/standings` | `?variant=frozen` for the frozen board | 200 `Standings`, full unless asked; each row also carries the student's `email`, so two students with one name can be told apart |
| `GET /api/admin/contests/{id}/reveal` | | 200 `{frozen: Standings, full: Standings, revealed_at, server_now}` |
| `POST /api/admin/contests/{id}/reveal` | | 200 `AdminContest`: students held on the frozen board see the full one |
| `GET /api/admin/contests/{id}/export.csv` | `?tz=Asia/Kolkata` | 200 `text/csv` attachment `<slug>-results.csv` |
| `GET /api/admin/contests/{id}/export.json` | | 200 JSON attachment `<slug>-results.json` |
| `GET /api/admin/contests/{id}/stats` | | 200 `{problems:[ProblemStats], started, server_now}`; allowed while the contest is live |
| `PUT /api/admin/contests/{id}/editorial` | `{"editorial_md":"...","published":true}`, at most 64 KB | 200 `AdminContest` |
| `GET /api/admin/contests/{id}/audit` | `?page=1&action=&actor=` | 200 `{entries:[AuditEntry], page, has_more, server_now}`, newest first, 200 per page |

Exam page actions need a manager of the contest, an admin or the owner (any other organiser gets `404`), except `PUT /api/admin/contests/{id}/exam/flags/{flag}/edit` which needs an admin or the owner (`403` for organisers). `reason` is 10 to 500 characters (`400 bad_request` with `fields.reason`). A student with no attempt in the contest is `404` (SEB browser mode requires only an existing user account). Each action writes one contest audit row (`exam_let_back`, `exam_allowance`, `exam_exits_reset`, `exam_exempt`, `exam_on_limit`, `exam_flag_reviewed`, `exam_flag_edited`, `exam_panel_mode`, `seb_turn_off`, `seb_browser_mode`) in the same transaction; a let back with minutes also writes an `extension` row.

### `ContestEdit` and `AdminContest`

`ContestEdit` holds the form's fields: `title`, `description_md`, `starts_at`, `ends_at`, `freeze_minutes`, `published`, `practice_after_end`, `min_gap_s` (0 to 3600), `max_per_problem` (1 to 1000), `unlimited_submissions` (false unless set), `languages`, `honour_text` (empty for the default), `hold_reveal`, `contact_email` (empty for none, else one email address of at most 254 characters, trimmed and lower-cased, checked like the site contact; a bad value is `400` with a `contact_email` field message; shown on the contest page to everyone who can open it, and cloned with the contest), `audience` (`everyone`, the default, or `invited`: only invited students take part, checked on every request and in the event stream; staff keep their levels; changing `everyone` to `invited` is `400` once any student has started), and the four exam options, each false unless set:

| Option | What it does |
|---|---|
| `full_screen` | asks for full screen when the student starts and counts each exit |
| `count_focus` | shows organisers the tab switches and focus losses, which are recorded in every contest |
| `block_paste` | the editor refuses pastes |
| `block_copy` | the statement refuses copies |

The measures apply only during a student's own contest time. Blocking happens in the browser; the server records and counts.

- The address (`slug`) is made from the title when the contest is created, numbered when taken (`week-6-2`), and never changes, so links keep working. `slug` is accepted in the body and ignored.
- `locked_code` (v2.1.1) is `shown`, `folded` or `hidden`, and applies to function problems only. A missing or empty value is `shown` on create and keeps the stored value on update; anything else is `400 bad_request` with a `locked_code` field message ("Choose shown, folded or hidden."). It is in `AdminContest`, is audited with the other settings, and is copied by clone. It is not in the student contest JSON.
- `exam_mode` (v2.2.5, false unless set), `exam_exit_limit` (0 to 20, 3 on create) and `exam_on_limit` (`end` or `record`, `end` when missing) set exam mode. Turning exam mode on forces the four options above on. `exam_mode` and `exam_exit_limit` can change until the contest starts; after that a change is `400 bad_request` with an `exam_mode` or `exam_exit_limit` field message ("Exam mode can't change after the contest starts." and "The exit limit can't change after the contest starts."; sending the stored value is fine, and the limit is only checked when exam mode is on). `exam_on_limit` can change at any time. A bad limit or value is `400` with the field's message. All three are in `AdminContest` and the student `Contest`, are audited with the other settings, and are copied by clone.
- `flag_policy` (`review`, `approve`, or `decline`; default `review`) and `panel_mode` (`off`, `flag`, or `cover`; default `flag`) (v2.2.7) configure incoming suspicious flags and the side panel check. Both may change before or after the contest starts; leaving either blank on update preserves its stored value. Invalid values return `400 bad_request` (`fields.flag_policy` "Choose review, approve or decline." and `fields.panel_mode` "Choose off, flag or cover."). Changing `panel_mode` in `PUT /api/admin/contests/{id}` publishes the same `contest` SSE event as `PUT .../exam/panel-mode`. Both are in `AdminContest`, audited with settings, and copied by clone; only `panel_mode` is exposed on the student `Contest` (when `exam_mode` is true), never `flag_policy`.
- `seb_required` (v3.0.0, false unless set) requires Safe Exam Browser on exam routes and requires `exam_mode` to be true (`400 bad_request` with `fields.seb_required` when `exam_mode` is false). It may change until the contest starts; after that a change is `400 bad_request` with `fields.seb_required` ("Require Safe Exam Browser can't change after the contest starts."). It is in `AdminContest` (alongside `seb_settings` `{"block_vm","allow_second_screen","allow_external_clipboard"}`, read-only `seb_settings_version`, which goes up on every settings change, and `seb_master_frozen_at`). `seb_settings` may change until the contest starts, then `409 seb_settings_locked`; spell check and zoom are always off and are not settings, audited with settings, and copied by clone. During the exam, staff waive SEB per student or for everyone via `/seb/{user}/browser-mode` and `/seb/turn-off`.
- `graded` (v2.2.0) says whether the contest's results earn contest points (see "Contest points"). It is chosen at creation: a create that leaves it out makes an ungraded contest, so existing callers keep working, and a save that leaves it out keeps the stored value. It may change until the contest starts and is locked from then on: a change after the start is `400 bad_request` with a `graded` field message ("Graded can't change after the contest starts."); sending the stored value again is fine. Every contest that started before v2.2.0 is ungraded and stays so. It is in `AdminContest` and in the student `Contest`, is audited with the other settings, and is copied by clone.
- `unlimited_submissions` (v2.2.5) removes the per-problem cap and makes `min_gap_s` apply across problems. It requires a wait of at least 10 seconds; a shorter wait is `422 bad_request` with `fields.min_gap_s` set to "With unlimited submissions, set a wait of at least 10 seconds." It is included in `AdminContest` and student `rules`, audited with the other settings, and copied by clone. `max_per_problem` remains required and within 1 to 1000, but is ignored while unlimited submissions is on.
- Defaults on create: practice after the end, a 30 s gap, 15 submissions per problem, unlimited submissions off, all four languages, no freeze, no exam options.
- Field rules: a title of 1 to 120 characters; an end after the start and at most 14 days later; a freeze shorter than the contest; at least one language from the list; a description up to 32 KB and an honour code up to 8 KB. Invalid fields are `400 bad_request` with `fields`.
- Publishing needs at least one problem, and every problem must still be the validated version that was added ("Problem B changed or lost its validation since it was added. Validate it and add it again.").

`AdminContest` is every `ContestEdit` field plus `id`, `slug`, `close_at` (the end plus the contest-wide extension), `default_honour_text`, `editorial_md`, `editorial_published`, `paused`, `extended_minutes`, `revealed_at`, `archived`, `archived_slug` (as for a problem), `state`, `created_at`, `updated_at`, `server_now`, and:

- `problems`: `[{label, problem_id, title, pinned_hash, ready, max_score, revision_id, rev, latest_revision_id, latest_rev, update_available, update_statement_only, reconstructed, deleted}]` (`deleted` only when true: the problem was deleted). `ready` is false when the problem changed since it was added. `update_available` is true when the problem has a newer validated revision than the pin, and `update_statement_only` when that revision changes only the statement. `reconstructed` is always false on a v1.2 database.
- `extensions`: `[{user_id, email, name, minutes, reason}]`. The reason can be health data and goes only to admins.
- Queue health, what the console's opening sentence and banners read:

| Field | Meaning |
|---|---|
| `queue.waiting` | this contest's Submit and Run jobs waiting for the judge, including those held by a pause |
| `queue.judging` | this contest's jobs a judge is running now |
| `queue.errors` | this contest's submissions that ended in a judge error and have not been judged again |
| `queue.oldest_wait_s` | seconds the oldest waiting job has waited; 0 when nothing waits |
| `judge_last_claim_at` | when any judge last asked for work, whether or not it got any; `null` when none has since the server started. A judge asks every few seconds, so a value more than a minute old means no judge is working |
| `unanswered` | this contest's questions with no answer yet |

### Choosing problems

`PUT .../problems` replaces the contest's problems: at most 26, each label a capital letter used once, each problem once. Each problem must exist, be validated and not be tagged `ai draft` (a person reads and saves an AI draft first); its content hash and subtask points are pinned. A problem whose origin is `ai` and for which no person has written a solution is `409 ai_unconfirmed` with the labels in `problems`, unless `ai_reason` (at least 10 characters) gives the organiser's reason to grade it as written; the reason goes to the audit log and is not asked again for this contest. Once a published contest has shown students its hidden tests in practice, a change that drops one of its problems is `400` with `fields.problems`. Errors name the label, never the problem's title.

### Update students now

`PUT .../problems/{label}/revision` moves the contest's pin of a label to the problem's newest validated revision, after an organiser edited a problem in a live contest.

- Once the contest has ended (now is at or after the close plus the longest personal extension) and the new revision's subtask points differ from the pinned ones, the update changes final scores and every student's total. Without `confirm_ended: true` the answer is `409 ended_scores_change` and nothing is written: the `error` has the usual `code` and `message` plus `existing: {problems: [{label, from: [40, 60], to: [30, 70]}], students: 12}`, where `students` counts the board's students whose total would change with their current submissions. The same request with `confirm_ended: true` applies it and writes one `ended_repin` audit row in place of the `revision` row. When no points differ, an ended contest updates as before, and a live or upcoming contest never asks. A student gets 403 either way.
- The pin and its subtask points change in one transaction with a `revision` audit row. Students of a published contest get a `statement` event and their next load serves the new statement.
- `announcement_md` is a prefilled announcement for the console to offer; it is not posted. With `rejudge_needed` (the tests, limits or checker changed) it says submissions will be judged again, and the console offers Rejudge.
- Errors: `404 not_found` (no such label, or the revision is not this problem's); `409 conflict` (the contest already uses this revision, or someone else moved the pin a moment ago); `409 not_ready` (the revision is not the validated version).

### Running a contest

- **Pause** stops the judge from taking the contest's submissions and runs; they still queue and nothing is lost. **Resume** lets them through in order.
- **Extend** answers `409 contest_ended` once the contest has closed: extending then would reopen it for every student. **Extra time** (`extensions/{user}`) answers `409 not_participant` unless the student has started or submitted; removing one with 0 minutes always works. An unknown user is `404`.
- **Rejudge** queues every submission of a problem, or one submission, again at priority 50 against the pinned revision; each goes back to `queued` and counts again once judged. Submissions still waiting on the old tests are included: their old job is cancelled and replaced; one already waiting on the current tests is left alone, so pressing Rejudge twice adds nothing. Both fields, or neither, is `400`; a label or submission not in the contest is `404`; a problem that no longer matches its pin is `409 not_ready`.
- **Feed** rows (`FeedRow`): `{id, user_id, name, email, problem_label, language, state, verdict, score, max_score, created_at, judged_at, practice, rejudged, typed_chars, pasted_chars, focus_losses, fullscreen_exits}`, newest first, 50 per page. `verdict` filters by a verdict code (`AC`, `WA`, `TLE`, `MLE`, `RE`, `CE`), `pending` (queued or running) or `error` (a judge error), in any case. An unknown `problem` label is `404`; a `user` that is not an id is `400`.
- **Reveal** answers `409 too_early` "The reveal opens when every student's time is up." until the close plus the longest extra time. The web app asks once, then shows students the full board.

### Export and stats

- CSV: `?tz=` (an IANA zone, optional) sets the zone the start times are written in; the web app sends the browser's, and a missing or unknown zone takes the server's own. Columns: `rank, name, email, started (<zone>)` (local time, `2026-10-28 20:12:05`), `total`, then one column per problem label, with `-` for a problem not tried. A cell starting with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading `'`, so a spreadsheet never runs a name as a formula.
- JSON: `{contest: AdminContest, standings: [Standings row plus email, started_at], submissions: [{id, user_id, problem_label, language, state, verdict, score, created_at, practice}], audit: [AuditEntry], exported_at}`. No code and no similar-code data.
- `ProblemStats`: `{label, title, deleted, max_score, attempted, solved, subtasks: [{idx, points, earned}], histogram: [{score, students}], median_attempts}`, over the students on the board and their submissions that count. `started` counts the students taking part, as the board does.
- Students excluded by a similar-code decision leave the board, the CSV and the JSON standings.

### `AuditEntry`

`{id, action, actor: {user_id, email, role}, details, created_at}`. The actor's email and role are as they were at the time. The table is append only (database triggers refuse every update and delete), and the JSON export carries the whole log, oldest first. `action` filters by one action; `actor` keeps rows whose actor email contains the text.

| `action` | `details` |
|---|---|
| `settings` | `{"changes": {"min_gap_s": {"from": 30, "to": 60}, ...}}`, times in Unix ms; the description and honour code are recorded as their sizes |
| `problems` | `{"from": [{label, problem_id, pinned_hash, revision_id, rev}], "to": [...]}` |
| `ai_problem` | `{label, problem_id, reason}`: an organiser's reason to grade an AI problem as written |
| `revision` | "Update students now": `{label, problem_id, from_revision_id, from_rev, to_revision_id, to_rev, statement_changed, judging_changed}` |
| `ended_repin` | "Update students now" confirmed on an ended contest whose points changed: the `revision` fields plus `points_from` and `points_to` |
| `extension` | `{user_id, from_minutes, minutes, reason_given}` |
| `extend` | `{minutes, extended_minutes}` |
| `pause`, `resume`, `reveal`, `archive` | `{}` |
| `restore` | `{slug}`: the slug the contest has again |
| `rejudge` | `{problem_label}` or `{submission_id}`, with `queued` and `revisions` |
| `editorial` | `{published, was_published, changed, bytes}`, when it is published or unpublished, or changed while published |
| `integrity_decision` | `{user_id, decision}`; the reason stays with the decision |
| `exam_flag_reviewed` | `{flag_id, user_id, kind, state, reason}`: first human review of a pending suspicious flag |
| `exam_flag_edited` | `{flag_id, user_id, kind, from, to, was_auto, reason}`: admin or owner edit of a reviewed or auto-triaged suspicious flag |
| `exam_panel_mode` | `{from, to, reason}`: live change of `panel_mode` from the Exam tab |

Show an unknown action by its name.

## Similar code (organiser)

After a contest an organiser runs a check for copied code, reads the ranked signals and the side-by-side view of a pair, downloads the similar pairs as CSV, and records one decision per student with a reason. Signals are reasons to look, not proof. The reviewer's guide is `docs/INTEGRITY.md`. Every route needs the organiser role, every answer carries `server_now`, and a signal, student or decision from another contest is a `404`. A reviewer never sees a signal, pair, timeline, count row or decision about themselves (a student since made an organiser). The read routes share the per-user read limit.

| Route | Request | Success |
|---|---|---|
| `POST /api/admin/contests/{id}/integrity/run` | no body | 202 `{run_id, server_now}`; the check runs in the background |
| `GET /api/admin/contests/{id}/integrity` | | 200 `Run` plus `users`, `problems` and `server_now`; `404` "This contest has not been checked yet." |
| `GET /api/admin/contests/{id}/integrity/pairs.csv` | | 200 `text/csv` attachment `<slug>-similar-pairs.csv`: one row per `similar` signal of the latest check, `problem, strength, score, name_a, email_a, submission_a, name_b, email_b, submission_b, checked_at` (UTC, RFC 3339) |
| `GET /api/admin/contests/{id}/integrity/signals/{signal}/pair` | | 200 `{a: Side, b: Side, server_now}` for a `similar` signal; any other kind is `404` |
| `GET /api/admin/contests/{id}/integrity/timeline/{user}` | | 200 `{moments: [Moment], server_now}`; `404` when the user neither accepted the rules nor submitted in this contest |
| `GET /api/admin/contests/{id}/integrity/counts` | | 200 `{counts: [{user_id, name, pastes, pasted_chars, focus_losses, fullscreen_exits}], server_now}`: what the editor recorded per student over the contest, most events first. Allowed at any time; the page shows it when an exam option is on |
| `GET /api/admin/contests/{id}/integrity/cases` | | 200 `{cases: [Case], server_now}`, newest first |
| `PUT /api/admin/contests/{id}/integrity/cases/{user}` | `{"decision":"warning","reason":"..."}` | 200 `{case: Case, server_now}`; replaces an earlier decision about the student |

### Shapes

- `Run`: `{id, state, started_at, finished_at, error?, stats: {students, submissions, problems, signals: {kind: n}, clusters}, signals: [Signal]}`. `state` is `running`, `done` or `error`; `error` is a sentence for people, and the cause is in the server log. Signals come strongest first. A new check replaces the contest's previous signals.
- `Signal`: `{id, problem_id, kind, strength, score, user_a, user_b?, submission_a?, submission_b?, evidence}`. `kind` is `similar`, `wrong_output`, `hardcoded` or `probing`; `strength` is `strong`, `moderate` or `weak`, with the raw `score` beside it (containment for `similar`, the number of tests for `wrong_output` and `hardcoded`, distinct results for `probing`). `evidence`: similar `{shared, spans_a, spans_b, language_a, language_b}`; wrong_output and hardcoded `{tests}`; probing `{distinct, attempts}`.
- `users`: `{id: {name, email}}` for every user a signal names; `problems`: `{id: {label, title}}`.
- `Side`: `{submission_id, user_id, language, source, created_at, spans: [{start, end}]}`; spans are byte offsets into `source`.
- `Moment`: `{at, kind, problem_id?, text}`, oldest first; `kind` is `submission`, `paste`, `blur`, `focus`, `fullscreen_exit`, `second_session` or `shared_device` (another student on the same browser and network; never a signal).
- `Case`: `{id, contest_id, user_id, name, email, decision, reason, decided_by, decided_at}`. `decision` is `no_action`, `warning` or `excluded`; the web app reads them as No action, Warning and Exclude from this contest. `excluded` takes the student off the board and the exports; a later `no_action` or `warning` brings them back. `decided_by` is the organiser's email.

### Rules and errors

| Status | When |
|---|---|
| 409 `contest_live` | "Check integrity after the contest ends for everyone.": before the close plus the longest extra time |
| 409 `already_running` | "A check is already running. Try again in a minute.": one check runs at a time on the server |
| 400 `bad_request` | an unknown decision; a reason under 10 characters ("Write the reason in a sentence or two.") or over 4,000 |
| 404 `not_found` | a decision about someone who did not take part |

A decision writes an `integrity_decision` row to the contest audit in the same transaction and refreshes the board. Check starts and decisions are logged with ids only, never reasons or code.

## Judge worker API

Used only by `podium-judge work`. It is served on its own listener, `PODIUM_JUDGE_LISTEN` (default `127.0.0.1:8081`, loopback only), never through Caddy, with no session cookies and no cross-site check. The request and response types live in `server/internal/judgeapi`, shared by both programs; the protocol, the worker and the sandbox are the proven core and v1.2 left them as they were.

- **Auth.** Every request sends `Authorization: Bearer <PODIUM_JUDGE_TOKEN>`. The server compares SHA-256 digests of the two tokens in constant time; anything else is `401 unauthorized`.
- **Bodies.** JSON with no unknown fields; at most 64 KB for a claim or toolchain report and 1 MB for a report; a malformed body is `400 bad_request`. An unknown route is `404 not_found`. The one non-JSON body is an uploaded output, at most 16 MB.
- **Protocol 4.** A judge and server of different protocols refuse each other with `426 protocol`. A run input may carry `"open": true` and a submit payload `"reveal": true`; the v1.2 server never sends `open`, and sends `reveal` only for practice and the organisers' workspace, when the judge reports `output` (the first 4 KB) on the first failing hidden test. The server refuses output on any other submit result.

### `POST /api/judge/claim` (judge)

Request: `{"kinds":["run","submit","generate","generate_inputs","validate"],"worker":"vm-1","version":"v2.0.0","isolate":"2.2.1","protocol":4,"toolchain":"<sha256>","wait_s":20}`. `worker`, `version` and `isolate` are logged and stored with the job. `protocol` left out means 1. `toolchain` is the hash the toolchain report returned; the server stores nothing.

| Status | Body |
|---|---|
| 204 | no queued job of those kinds (unknown kinds are ignored) |
| 200 | `{"job_id":41,"kind":"validate","lease":"<secret>","lease_seconds":60,"payload":{...}}` |
| 426 `protocol` | "judge protocol 4 needed, this judge speaks 3: install the same release on both". The judge stops with exit status 3, which `podium-judge.service` does not restart. Five `401` answers in a row stop it with exit status 4 |
| 400 `bad_request` | a body with an unknown field, or `wait_s` outside 0 to 20 |

The next job is the queued one with the lowest priority number, then the oldest, except that:

- jobs of a paused contest wait in the queue until it resumes;
- after a `run` is claimed, the next claim takes the best job of another kind when one waits, so runs can never starve submissions;
- while any contest is live (from its start to its close plus the longest extra time), at most one `validate`, `generate` or `generate_inputs` job is leased at a time, so setters' work never takes more than one lane from students' judging.

| Kind | Priority | What the worker does |
|---|---|---|
| `run` | 10 | compile, run each input, check examples against their expected output, report an output excerpt and stderr |
| `submit` | 20 plus the number of this user's judged submissions on the problem, at most 30 | compile, judge the examples, then each subtask in order |
| rejudge (`submit`) | 50 | as `submit` |
| practice (`submit`) | 60 | as `submit` |
| `generate`, `generate_inputs` | 85 | run the reference on each input and upload the outputs, or run the generator per planned test and upload the inputs |
| `validate` | 90 | compile and run the reference, brute force, validator and checker on every test |

The `submit` priority is the fair queue: a student's first submission on a problem goes ahead of someone's tenth.

Payloads, in `judgeapi`:

- `validate`: `{problem_id, content_hash, time_limit_ms, memory_limit_mb, checker: {type, epsilon, source_sha?}, programs: {reference, brute, validator}, tests: [{idx, sample, input_sha, output_sha}], points}`.
- `submit`: `{submission_id, program: {language, source_sha}, time_limit_ms, memory_limit_mb, checker, tests: [{idx, sample, subtask, input_sha, output_sha}], subtasks: [{idx, points}], stop_on_sample_fail, reveal?}`, examples first, then each subtask's tests in order. A failing example stops everything (`stop_on_sample_fail` is always true); a failing test stops the rest of its subtask. Every test not run is still reported, as `SK`.
- `run`: `{submission_id, program, limits, checker, inputs: [{idx, input_sha, expected_sha?}]}`; examples carry `expected_sha`, your own input has `idx` 0 and none.
- `generate`: `{problem_id, content_hash, program, limits, all, then_validate?, inputs: [{idx, input_sha}]}`.
- `generate_inputs`: `{problem_id, content_hash, plan_hash, generator, time_limit_ms, memory_limit_mb, tests: [{idx, subtask, seed, args}]}`.

### `POST /api/judge/toolchain` (judge)

Sent once when the judge starts. Request: `{"protocol":4,"toolchain":{"gcc","java","python","node","isolate","kernel"}}`: the first line of each tool's version output, `missing` when the tool cannot run, each at most 200 bytes of UTF-8.

| Status | Body |
|---|---|
| 200 | `{"hash":"<sha256>"}` of the toolchain's JSON; the server logs the versions and stores nothing |
| 400 `bad_report` | a field over 200 bytes or not UTF-8 |
| 426 `protocol` | as for a claim |

### `GET /api/judge/blob/{sha}` (judge)

Headers `X-Podium-Job: <job_id>` and `X-Podium-Lease: <lease>`, in headers so they never reach a log with the URL.

| Status | Body |
|---|---|
| 200 | the file, `application/octet-stream`, with `Content-Length` |
| 404 `not_found` | a malformed hash, no job header, a lease that is not current, a file this job does not need, or a missing file |

A worker fetches only the sources, checker and tests of a job it holds, so a leaked token alone does not expose the problems. The worker hashes every download again before using or caching it.

### `PUT /api/judge/blob/{sha}` (judge)

Uploads one output of a `generate` job, or one input of a `generate_inputs` job. Headers as for downloads; the body is the raw bytes, at most 16 MB; `{sha}` is the SHA-256 of the body in hex.

| Status | Body |
|---|---|
| 204 | stored, and noted as uploaded by this job |
| 409 `lease` | the lease is not current, the job takes no uploads, or it has used its budget (one per input or planned test, plus 2). The slot is reserved before the body is read and given back if the upload fails |
| 413 `too_large` | over 16 MB |
| 400 `bad_upload` | the body does not hash to `{sha}` |

The body streams to a temporary file while it is hashed and is renamed into place only if the hash matches. Uploads nothing used are deleted when the job closes. A report names each upload by its hash, and the server refuses any hash this job did not upload.

### `POST /api/judge/report` (judge)

```json
{ "job_id": 41, "lease": "<secret>",
  "compile": [ { "role": "reference", "verdict": "OK", "output": "" } ],
  "results": [ { "idx": 1, "role": "reference", "verdict": "AC", "time_ms": 2, "memory_kb": 980, "message": "" } ],
  "final": false, "fatal": "" }
```

| Status | Body |
|---|---|
| 200 | `{"lease_seconds":60}`: the lease lasts that long again |
| 400 `bad_report` | the results do not fit the job; `message` says why |
| 409 `lease` | the lease is unknown, expired and handed to another worker, or the job is closed: drop the job |

- Results are appended. Each compile role, and each (test, role) pair, may be reported once.
- Every result is checked against the payload: the test exists, the role is one the job has, compile verdicts are `OK` or `CE`, test verdicts are from the lists above, time is 0 to 600,000 ms, memory 0 to 8 GB, messages at most 256 bytes and compile output at most 16 KB, all valid UTF-8.
- `output` is refused on a `submit` result except the revealed test, and accepted (4 KB) on a `run`; `stderr` only on a `run`; `output_sha` on a `submit` is the hash of the program's output, and on `generate` and `generate_inputs` it must name an upload of this job.
- An empty report is a heartbeat; the worker sends one every 20 s during a long compile or test.
- `final: true` closes the job. The server computes the summary, score and verdict itself from the stored results; it never takes a whole-problem or whole-submission verdict from the judge.
- A non-empty `fatal` closes the job as an error (for example isolate failed); its text, up to 500 characters, is shown to the setter.

### Leases and deadlines

| Rule | Value |
|---|---|
| Lease | 60 s from the claim or the last report; stored only as its SHA-256 |
| Expiry | a sweep every 10 s returns jobs with an expired lease to the queue and deletes their results; the next worker starts again |
| Attempts | the third expired lease fails the job: "The judge stopped responding three times. Check podium-judge's log." |
| Deadline | set at the first claim and kept across attempts; a job still running then fails even if its worker keeps reporting |
| `validate` | 4 minutes plus, per test, 3 minutes and six times the time limit, at most 2 hours |
| `submit` | 2 minutes plus, per test, 25 s and six times the time limit, at most 1 hour |
| `run` | 2 minutes plus, per input, 25 s and six times the time limit, at most 30 minutes |
| `generate` | 2 minutes plus, per input, 30 s and six times the time limit, at most 1 hour |
| A failed job | a submission ends in `error` and is not counted; a run ends in `error`; a generation applies nothing |

## Changes in v2.1.0

Each stage of v2.1.0 describes its new or changed routes under its own heading below; the route tables above are updated by the same stage.

### Stage A: AI edit

`POST /api/admin/problems/{id}/ai-edit` changes in three ways. A request without new fields behaves as before.

- **A reply that leaves keys out is repaired.** When the model's `problem.yaml` lacks a top-level key the current one has, the server puts the current value back, and does the same for each subtask's `generator_args` when the number of subtasks is unchanged. The one exception: `generator` and `generator_args` are not put back when the reply sends `tests.yaml`. A key that names a file is put back even when the reply sends that file, and the edited file is used under it. The 200 answer lists what was put back in `kept`, from a fixed list: `the test generator`, `the generator settings of each subtask`, `the input validator`, `the brute force`, `the checker`, `the samples`, `the limits`, `the starting code`, `the locked code`, `other settings`. `kept` is `[]` when nothing was.
- **One repair retry.** A reply the pack parser refuses, an answer that is not JSON in the schema, and a cut-off answer get one more call inside the same 3 minutes, carrying the reasons (or asking for a shorter answer). Refusals of policy and provider failures are not retried.
- **Refusals carry what the AI sent back.**

200 now also returns `"kept": ["the test generator"]`.

| Status and code | When |
|---|---|
| 422 `invalid_answer` | `message` is "The AI's edit would break this problem, so nothing was saved. Press Ask for a draft to try again, describe a smaller change, or rewrite the whole problem."; `problems` lists the reasons (at most 20, then "And N more."): after the retry for a parser refusal, at once for a policy refusal (test data in the reply, a changed slug, more than 40 files, a file that is not a pack file, no change after the kept keys came back). An oversized edit keeps its own message |
| 422 `mode_change` | the reply changes `mode`. A reply that leaves `mode` out is not a change. `message`: "Edit with AI cannot change whether students write a whole program or one function. Use Rewrite with AI and choose there." No retry |

Both 422 answers add `error.sent_back`, so the page can show what the model returned:

```json
{"error": {"code": "invalid_answer", "message": "...", "problems": ["..."],
  "sent_back": {"answers": [
    {"summary": "...", "files": [{"path": "problem.yaml", "content": "..."}], "cut": false}]}}}
```

`answers` is newest first and holds two entries when the retry ran. The text comes from this response only and is never stored. Test data (`tests/`) is left out. All `content` together is capped at 200 KB; `cut` says an answer was shortened. An answer that was not JSON has no files to show and no entry. A refusal is logged with the user id, problem id, provider, model, the reply's file names, the number of reasons and the first 200 characters of each, never content and never the key.

### Stage B: keep me signed in

By default nothing changes: every role is on "Nobody", the cookie has no `Max-Age` and a session ends 12 hours after sign-in. The owner can let each role stay signed in. A kept (remembered) session has a cookie with a `Max-Age` (`Path=/; Max-Age=2592000; HttpOnly; SameSite=Lax`, plus `Secure` on https, for 30 days), and the server renews it on a use at least an hour after the last renewal by sending the same cookie again with a new `Max-Age`. A request without any of the new fields behaves as before.

- **The tick.** `GET /api/auth/google/start?next=/path&remember=1` carries the person's tick. It travels inside the signed sign-in state cookie (`r`), so it cannot be added on the way back from Google; a state made without it reads as no tick. `POST /api/auth/test-signin` takes `"remember": true` the same way. Whether the tick counts depends on the person's role once Google has answered: a role on "Everyone" is kept whatever the tick says, "Each person chooses" is kept only when ticked, "Nobody" is never kept. A tick that is not used sets a 2 minute cookie `podium_notice=keep_ignored` (not HttpOnly, `Path=/`) that the web app reads once and clears.
- **`GET /api/auth/config`** gains `keep_signed_in: {"offer_tick": true, "days": 30, "until_sign_out": false}`. `offer_tick` is true only when students are on "Each person chooses". The `sessions` row of `retention` says what the setting does while any role is kept, for example "12 hours after sign-in, or 30 days after last use for people who stay signed in"; with every role on "Nobody" it is the fixed "12 hours after sign-in".
- **`GET /api/me`** gains `keep_mode` (`nobody`, `choose` or `everyone`: what the setting says for this person's role) and `remembered` (this session is a kept one).
- **`PUT /api/me/keep-signed-in`** (student, so any signed-in person): `{"keep": true}` turns the current session into a kept one, `{"keep": false}` back into an ordinary one that ends 12 hours after the original sign-in (turning it off and on does not give a fresh 12 hours; if that time has passed the session ends and the answer is `401 signed_out`). The cookie is sent again. `200 {"remembered": true}`. `400 bad_request` without `keep`; `409 conflict` "Podium does not let you choose whether to stay signed in." unless the person's role is on "Each person chooses". The account menu shows this switch to organisers, admins and owners.
- **`GET /api/admin/keep-signed-in`** (owner): `{"policy": {"students": "nobody", "organisers": "nobody", "admins": "nobody", "owner": "nobody", "days": 30, "until_sign_out": false}, "remembered": {"students": 0, "organisers": 0, "admins": 0, "owner": 0}, "you_remembered": false}`. `remembered` counts people (not sessions) holding a kept session, by role.
- **`PUT /api/admin/keep-signed-in`** (owner): the whole `policy`, every field required (`400 bad_request` "Send students, organisers, admins, owner, days and until_sign_out." otherwise). Each role is `nobody`, `choose` or `everyone`; `days` is 1 to 365 and is ignored, and not checked, while `until_sign_out` is true (the stored days are kept). A bad field is `400` with `error.fields`: `days` "Enter a whole number of days from 1 to 365.", or the role "Choose Nobody, Each person chooses or Everyone." `200 {"policy": {...}, "signed_out": 42}`. A role set to "Nobody" has its kept sessions ended in the same transaction and `signed_out` counts them. A save that changes nothing writes nothing, and no audit row. Each change writes one `keep_signed_in_changed` site audit row (the new setting and `sessions_ended`).
- **Idle period.** A kept session on a role that is on "Nobody" is refused and deleted at its next request (a race with a save, or a role change by other means). A kept session ends when it has not been used for `days` days (400 days with `until_sign_out`, the longest a browser keeps a cookie), the stored expiry moving forward on use at most once an hour. A shorter period applies at each session's next use and at the hourly cleanup.
- **Ending a session on the server** (sign-out, disabling, ending someone's sessions, removing, a Google reset, the run-mode change, the hourly cleanup, a session found expired, the switch to "Nobody") forgets that session's AI provider keys. A role change ends the person's kept sessions (an ordinary session stays and is read with the new role); revoking an organiser ends all of them.

Migration `0016_v210_sessions.sql` adds `sessions.remember` (0 or 1, default 0) and `sessions.last_seen_at`. Every session that exists at the upgrade is ordinary.

### Stage C: security

A `POST`, `PUT`, `PATCH` or `DELETE` under `/api/` that carries the session cookie and has neither an `Origin` nor a `Sec-Fetch-Site` header is refused with `403 cross_site` and the message "This request had no Origin or Sec-Fetch-Site header and was refused. Use the web app, or send an Origin header equal to the server address." Every browser sends one of the two on a write; a script that replays a cookie must send `Origin` equal to `PODIUM_BASE_URL`. Nothing changes when either header is present (the checks in "Cross-site requests" above still apply), for `GET`, `HEAD` and `OPTIONS`, for a request with no session cookie (the sign-in start, the Google callback), or for the judge's bearer-token API, which is a separate listener and carries no cookie.

### Stage F: function problems from the wizard

#### Wizard request: one function

`POST /api/admin/ai/wizard` takes two new optional fields. A request without them is a whole-program run exactly as before.

| Field | Values | Default | Refusal |
|---|---|---|---|
| `students_write` | `"program"`, `"function"` | `"program"` | 400 `bad_request`: "Choose a whole program or one function." |
| `java_lists` | `"array"`, `"arraylist"`, `"either"` | `"array"` | 400 `bad_request`: "Choose arrays, ArrayList or either." `"either"` asks for a Java starting code with both forms and a second Java solution; the proof then runs two solution jobs and two starting-code jobs for Java and offers Java only if all four pass. Ignored when `students_write` is `"program"`. |

For a function run the AI writes a function problem: the draft has mode `function`, and the C++ reference and brute force are bare functions. The draft is saved with every language the AI returned, then input generation is queued carrying the AI's solution for each language other than the reference's. When the outputs exist, the chain queues one proof job per language (see `GET .../proof` below) and then the normal validation. The response and the `Wizard` object are the same as for a whole program: a function run ends `draft_created` with `problem_id`, and its progress is read from `GET /api/admin/problems/{id}/proof`. The caller needs an organiser, admin or owner session and a key, as for any wizard run.

#### Refusals while a language is being checked

While Podium proves the languages of a function problem on the judge, the problem is "being checked": a proof job, or a generate job that will queue one, is waiting or running. Each of the following is refused with `409` and the code `checking`, and nothing is changed. They are allowed again when the last proof job closes.

| Request | Message |
|---|---|
| `POST /api/admin/problems/{id}/validate`, `POST /api/admin/problems/{id}/generate`, `POST /api/admin/problems/{id}/generate-inputs` and `POST /api/admin/problems/{id}/ai-edit/{draft}/accept` (the draft stays and can be accepted after the round) | `Podium is still checking the languages of this problem.` |
| `PUT /api/admin/contests/{id}/problems`, `POST /api/admin/contests/{id}/clone` and `PUT /api/admin/contests/{id}/problems/{label}/revision` (pinning the problem) | `The problem for label B is still being checked. Try again in a few minutes.` The label is the contest's label for the problem, here B. |
| `POST /api/workspace/{problem}/run` and `.../submit`, for an attempt that has no contest pin (an organiser trying a problem outside a contest) | `This problem is being checked. Try again in a few minutes.` A run or submit in a contest that pins a revision is not refused: it is judged on the pinned revision. |

The body is the usual `{"error": {"code": "checking", "message": "..."}}`. Each check runs in the same write transaction as the action it guards, so a request cannot slip in between the check and the action. Plain edits of the problem (`PUT /api/admin/problems/{id}`, replacing tests) are not refused: a proof that finds the problem changed discards its result.

#### Language checks

Three routes, all for organisers, admins and the owner (`organiser` level) (a student gets 403, a signed-out request 401). Any organiser may use them on any problem, as with the other problem routes. `{language}` is `cpp17`, `java21`, `python3` or `node22`; any other value is 400 `bad_request`: "Choose C++17, Java 21, Python 3 or JavaScript." A request body with a field not listed here is 400 `bad_request`, and a body that is not sent as `application/json` is 415 `bad_request` "Send the request body as application/json." Hidden test data never appears in a response or in a request to a model.

**`GET /api/admin/problems/{id}/proof`** returns what is known about each language.

```json
{"checking": true, "progress": {"done": 2, "total": 4, "current": "java21"},
 "languages": [{"language": "java21", "offered": false, "result": "failed", "reason": "wrong_answer",
   "failed": 3, "total": 12, "variant": "", "compiler": "", "tests": [{"idx": 4, "verdict": "WA"}], "current": true, "source": "wizard"}],
 "applied": {"kept": "reference_failed", "validating": false, "hash": "..."}, "server_now": 1792190392359}
```

- `languages` always lists the four languages in the order cpp17, java21, python3, node22, and is empty for a whole-program problem.
- `offered` is live. `result` is `passed`, `failed`, `unchecked` (the judge could not run it) or `none` (never checked). `reason` is empty for a pass, else `compile_error`, `wrong_answer`, `runtime_error`, `time_limit`, `memory_limit`, `output_limit`, `judge_error`, `internal_error`, `no_report`, `skipped` or `ignores_function`. `ignores_function` means the untouched starting code was accepted on every test, so the locked code passes without the student's function; show it as "The locked code passes without the student's function." Every language's round has a starting-code job that runs the tests, so a wizard round for four languages has 7 jobs and `progress.total` counts them. `compiler` holds at most 10 lines of compiler output. `tests` holds at most 60 failed tests as index and verdict only.
- `variant` is the Java form the language's worst job proved when its starting code has two forms (for example `"ArrayList<Integer>"`), else `""`. A wizard round with `java_lists` `"either"` has 9 jobs for four languages, and Java's `reason`, `failed` and `total` are those of the worst of its four jobs.
- `current` is false when the result is from other content than the problem has now. An edit of a starting code alone does not turn it false (the content hash leaves starting code out); the apply step still skips such a language. `source` is `wizard`, `fix` or `check`.
- `progress` is present only while `checking` is true; `total` is 0 until the first proof job is queued.
- `applied` is what the newest finished round did: `kept` (`reference_failed`, `reference_unchecked`, `not_added`), `discarded` (`gone`, `changed`), `removed` (language ids), `added`, `stale`, `validating`, `error`, `hash`. It is absent when no round has finished.
- Refusals: 404 `not_found` "There is no such problem."; 409 `deleted`.

**`POST /api/admin/problems/{id}/languages/{language}/check`**, request `{"solution": "<the student's function>"}`, queues one check of an offered language. It never changes the problem, pass or fail. Response `202`:

```json
{"state": "checking", "language": "java21", "server_now": 1792190392359}
```

The pasted solution is used for this check and is not saved with the problem (it lives only as a file the job names until garbage collection). Poll `GET .../proof` until `checking` is false.

| Status, code | Message |
|---|---|
| 400 `bad_request` | Choose C++17, Java 21, Python 3 or JavaScript. (unknown language) |
| 400 `bad_request` | Paste a solution of at most 64 KB. (empty, blank, longer than 64 KB, or the field missing) |
| 404 `not_found` | There is no such problem. |
| 409 `deleted` | This problem was deleted and cannot be changed. |
| 409 `not_function` | Only a function problem has languages to check. |
| 409 `not_offered` | Java 21 is not offered. Write its locked code and starting code and save, or use Fix Java 21 with AI. (the language name is the one in the path) |
| 409 `checking` | Podium is still checking the languages of this problem. |
| 409 `not_ready` | The problem is not ready. Fix these first. (with `problems`) |

**`POST /api/admin/problems/{id}/languages/{language}/ai-fix`**, request `{"provider": "<id or empty>"}` (the object may be empty; empty means the active key), asks the model to write a language that is not offered, from the statement, the reference, the public sample tests and the language's last failure. The language is added only if every test passes. The key and the one-request slot are the wizard's. Response `202`:

```json
{"state": "checking", "language": "java21", "provider": "anthropic", "model": "claude-x", "server_now": 1792190392359}
```

Refusals, in the order they are checked: 400 `bad_request` (language), 404 `not_found`, 409 `deleted`, 409 `not_function`, 409 `already_offered` "Java 21 is already offered. Use Check Java 21 to test it.", 409 `checking`, 409 `not_ready`, then 409 `no_key` "Add a key first." or `no_model`, 429 `busy` "One AI request at a time. Wait for the current one to finish.", 502 (the provider failed or declined; the message is the wizard's), 422 `invalid_answer` "The AI's Java 21 code could not be used, so nothing was changed. Press Fix again, or write the code yourself." (with `problems` listing why, after one retry), and 409 `changed` "The problem changed while the AI was working. Press Fix again." when the problem was edited during the call.

### Stage K: other AI providers

Provider ids accepted by `PUT /api/admin/ai/key`, `GET /api/admin/ai/models`, `DELETE /api/admin/ai/key`, the wizard, `ai-fix` and `ai-edit`: `anthropic`, `openai`, `gemini`, `openrouter`, `groq` (and `fake` in testing mode). Any other value, including an address, is 400 `bad_request` "Choose one of the providers in the list."; a request body with a field the route does not know (such as `base_url`) is refused. The host of `openrouter` and `groq` is fixed in the server; nothing in a request can set it. Roles and every other refusal are as for the built-in providers.

For `openrouter` and `groq` a model id may also contain `/` (for example `vendor/model:free`). The key is checked by `GET /key` on OpenRouter (a public listing would not prove a key) and by the model listing on Groq. With no model, the answer lists the host's models; a host with no list answers 400 `bad_key` "Enter the model id.".

Errors of a draft, a fix or an edit with these hosts (the `code` of a wizard's `error`, or of the 502 body; "<provider>" is OpenRouter or Groq):

| Code | When | Message |
|---|---|---|
| `key_refused` | 401 | "<provider> refused the key. Check it and paste it again." |
| `no_quota` | 402 | "<provider> says this key's account has no credit left. Check the plan on <provider>, or use another key." |
| `no_access` | 403 | "<provider> says this key cannot use <model>. Choose another model or key." |
| `model_not_found` | 404 | "<provider> does not offer the model <model> to this key. Choose another model." |
| `bad_request` | 413 | "<provider> says the text is too large for this model or plan. Use a shorter text or choose another model." |
| `rate_limited` | 429, not retried | "<provider> is busy or your free limit is used up. Wait a minute and ask again, or choose another model." |
| `unavailable` | 408, 5xx (tried again twice) | "The provider is unavailable. Try again in a few minutes." |
| `bad_request` | other 4xx | "<provider> could not accept the request. Try a shorter text or another model." |
| `too_large` | an answer over 16 MB | "The answer was too large to use. Ask for a smaller problem." |
| `cut_off` | `finish_reason` `length` (asks once for a shorter answer) | "The answer was cut off before it was complete." |
| `refused` | a refusal or `content_filter` | "The model declined this request. Rephrase it and try again." |

The provider's error body is read for the status only; it is never shown or logged.

### Stage W: rewrite with AI

**`POST /api/admin/ai/wizard`** takes one more optional field, `rewrite_of` (a problem id). It is read in paste mode only; with `mode` `brief` it is 400 `bad_request` "Choose paste to rewrite a problem.". `text` is then what should change, not a problem: it must have text (400 `bad_request` "Say what should change.") and at most 4,000 characters (400 "Keep what should change under 4000 characters."). The server reads the problem and sends the AI its title, limits, checker, difficulty, tags, mode, statement, reference solution and sample tests (the tests listed in `samples`, each cut at 4 KB), never a hidden test. `students_write` and `java_lists` work as for any run; a request without `rewrite_of` behaves as before. A problem that does not exist is 404 `not_found`, a deleted one 409 `deleted`, an archived one 409 `archived` "<title> is archived. Restore it first, then rewrite it.". Roles as for the wizard (organiser and above).

**`GET /api/admin/ai/wizard/{id}`** and the `wizard` event carry `"rewrite_of": {"problem_id", "base", "title"}` for a rewrite run and leave the field out for any other run. `base` is a fingerprint of the old problem's pack files (without test data) and test hashes when the run began; the web app keeps it with the draft and sends it back to Replace. The run itself is the ordinary wizard run: its result is a draft problem with its own slug.

**`POST /api/admin/problems/{id}/replace-with-rewrite`** puts a rewrite on problem `{id}`. Organiser and above; a student is 403, no session 401.

| Request | Response |
|---|---|
| `{"draft_id": 41, "base": "<from the run, at most 128 characters>", "tz": "Asia/Kolkata"}` (`tz` is optional) | 200 `{"problem_id","copy_id","copy_title","validation_queued","not_ready":[...]}` |

In one transaction it inserts an archived copy of the problem (its content, tests, validation state and original slug, titled "<title> (before rewrite, <d Mon yyyy>)"), saves the draft's content over the problem as one new revision with the reason "Replaced with an AI rewrite" (id, slug, author and history stay), marks it origin `ai` with the `ai draft` tag and withdraws its validation, and archives the draft. After the commit it queues Validate, as Accept does for an AI edit: `validation_queued` is `false` and `not_ready` lists why when the content cannot be validated. Nothing is written when it is refused.

| Status and code | When, and the message |
|---|---|
| 400 `bad_request` | `draft_id` or `base` missing, or `base` longer than 128 characters; the draft is the problem itself or is not an AI draft (`fields.draft_id`) |
| 404 `not_found` | the problem or the draft does not exist |
| 409 `not_validated` | the draft has not passed Validate: "Validate this rewrite first." |
| 409 `rewrite_gone` | the draft is archived or deleted: "This rewrite is archived or deleted, so it cannot replace <title>. Rewrite it again." This is also the answer to a second Replace of the same draft |
| 409 `deleted` | "<title> was deleted, so it cannot be replaced. Keep this rewrite as its own problem." |
| 409 `archived` | "<title> is archived, so it cannot be replaced. Restore it first, or keep this rewrite as its own problem." |
| 409 `changed` | the problem's fingerprint is not `base`: "<title> changed after this rewrite began. Rewrite it again, or keep this rewrite as its own problem." |
| 409 `contest_running` | a running contest pins it: "A contest that is running uses <title>, so it cannot be replaced now. Try again after the contest ends, or keep this rewrite as its own problem." |
| 409 `in_use` | a student has a submission, Run or saved code for the problem (staff rows do not count): "Students have submitted or saved code for <title>, so it cannot be replaced. Keep this rewrite as its own problem and use it in new contests." |
| 409 `checking` | a language check of the problem is open: "Podium is still checking the languages of this problem." |

The copy's date is the day in the zone `tz` names (the browser's IANA zone, so it matches the confirm dialog); a `tz` that is missing, longer than 64 characters or unknown to the server is ignored and the server's own zone is used. <title> is the problem's title when Replace was pressed. A contest that is not running keeps the revision it is pinned to; "Update students now" moves it, and refuses an AI draft that is not confirmed. No migration; the archived copy is an ordinary archived problem, restored with `POST /api/admin/problems/{id}/restore`.

### Stage H: bring back a version

**`GET /api/admin/problems/{id}/revisions`** lists the problem's history. Organiser and above; a student is 403, no session 401. 404 `not_found` for an unknown problem, 409 `deleted` for a deleted one. It answers `{"revisions": [...], "total": 7}` with the newest 50 revisions, newest first. Each is `{"id", "rev", "created_at" (ms), "created_by" (user id, 0 when the server made it), "reason", "current", "can_bring_back"}`. `current` is true for the newest only. `can_bring_back` is true when the version recorded its generator arguments and every file it names (the programs, the checker and the tests) is still stored; a version made before v2.1.0 is false, and so is one older than the problem's last three revisions unless a contest or a submission pins it. The answer carries no program text and no test data.

**`POST /api/admin/problems/{id}/revisions/{revision}/bring-back`** writes revision `{revision}` (the revision's `id`, not its number) back onto the problem. Organiser and above. No request body.

| Request | Response |
|---|---|
| none | 200 `{"problem_id","revision_id","rev","validation_queued","not_ready":[...]}`; `revision_id` and `rev` are the new revision |

In one transaction the server saves the version's title, statement, limits, checker, samples, subtasks with their generator arguments, tests, programs, starting code and locked code over the problem as one new revision with the reason "Brought back version <n>". The id, slug, tags, difficulty, generator plan and origin stay as they are now, and so does the mark that a person wrote the solution, except that for an AI draft whose reference or brute force the version changes the mark is cleared. The validation is withdrawn, and Validate is queued after the commit as for Replace (`validation_queued` false and `not_ready` listing why when the content cannot be validated). A contest that holds the problem keeps the revision it is pinned to until "Update students now". Nothing is written when the call is refused. No migration.

| Status and code | When, and the message |
|---|---|
| 404 `not_found` | the problem does not exist, or the revision does not exist or belongs to another problem; a path id that is not a positive number |
| 409 `deleted` | the problem was deleted |
| 409 `archived` | "<title> is archived, so a version cannot be brought back. Restore it first." |
| 409 `contest_running` | a running contest pins it: "A contest that is running uses this problem. Try again after it ends." |
| 409 `in_use` | a student has a submission, Run or saved code for the problem (staff rows do not count): "Students have code for this problem, so an older version cannot replace it. Copy it as a new problem instead." |
| 409 `checking` | a language check of the problem is open: "Podium is still checking the languages of this problem." |
| 409 `not_kept` | the version is not complete: "This version's files were not kept, so it cannot be brought back." |
| 409 `current` | the version is the problem's current one: "This is already the current version." |
| 409 `mode_locked` | the version's mode differs and any submission or draft exists (the existing rule for a mode change) |

### Stage J: judge protocol

**Protocol 4 (v2.1.0): `wait_s`.** The claim request may carry `wait_s`, a whole number of seconds from 0 to 20 (left out means 0, the answer at once of protocol 3). When nothing is claimable the server holds the request and answers when a job becomes claimable or the wait ends; the answers are the same as for a claim without it: `200` with the job, or `204` for no job (also when the wait ends, when the server begins to shut down, and when 64 claims are already held). A job queued, a job closed, a lease requeued and a contest resumed each wake held claims; a held claim also looks again every 2 s. A lease starts when the claim is answered, not when it was sent. A `wait_s` below 0 or above 20 is `400 bad_request`. Protocol 4 also changes the order in which queued Runs are claimed after a contest ends: a Run whose author's contest time (the close plus their extension) is over is claimed only when no other job is claimable, and a practice Run is queued at priority 60; nothing in the request or response changes for it.

## Static files

Every path that is not under `/api/` serves the embedded web app (`server/internal/webui`), for `GET` and `HEAD` only.

| Path | Answer |
|---|---|
| `/assets/*` (hashed build output) | the file, `Cache-Control: public, max-age=31536000, immutable` |
| other files of the build (`/favicon.svg`, `/fonts/*`, `/theme-init.js`) | the file, `public, max-age=3600` |
| a path ending in `/` (not `/` itself) | `301` to the same path without it, query kept |
| `/progress`, `/notices`, `/contact`, `/integrity` and `/integrity/*` (v1.1 pages) | `301` to `/` |
| `/robots.txt` | `User-agent: *`, `Allow: /$`, `Disallow: /` and `Sitemap: <base URL>/sitemap.xml`, `public, max-age=3600` (v1.3: only the landing page is for search engines) |
| `/sitemap.xml` | the one URL `<base URL>/`, `application/xml`, `public, max-age=3600` |
| a missing path with an extension | `404`, so an old hashed chunk after a deploy fails clearly instead of loading `index.html` as JavaScript |
| `/` without a session cookie | the prerendered landing page `landing.html` (v1.3), its `%BASE_URL%` filled with the base URL, `Cache-Control: private, no-store`, `Vary: Cookie`, no `X-Robots-Tag` |
| `/` with a session cookie | `index.html`, `private, no-store`, `Vary: Cookie`, `X-Robots-Tag: noindex` |
| `/signin`, `/privacy`, `/me`, and anything under `/contests/` or `/admin/` | `index.html`, `no-cache`, `X-Robots-Tag: noindex` |
| any other path | `index.html` with status `404`, `no-cache`, `X-Robots-Tag: noindex`; the app shows its "Page not found" page |

Podium is a college tool behind sign-in, so every page but the signed-out landing page says `noindex`, and `robots.txt` allows only `/`. The web app routes on the client. The server's list of app paths is checked against the router's table (`web/src/lib/routing.ts`) by `TestRoutesMatchRouter`, so a new screen cannot answer 404 by mistake.

**Review before saving (v2.1.1).** `POST /api/admin/ai/wizard` takes an optional boolean `review` (missing means false). A run with review keeps the model's answer and creates nothing: it ends in state `review` (the `wizard` event and `GET /api/admin/ai/wizard/{id}` say so, with no `problem_id`), also when the answer failed the checks and the provider sent text. It ends in `error` only when the provider sent nothing usable. A review run keeps up to 2 MB of the answer instead of 200 KB, with the key removed before the cut. `GET .../answer` then adds `kind` (`program` or `function`), `java_lists` (empty for a program), `rewrite_of` (the same object as the run's, for a rewrite) and `repairs`, the notes on what Create draft will change, worked out from `text` on each read; `repairs` is `[]` for a run without review or a cut answer.

`POST /api/admin/ai/drafts` (organiser and above) takes `answer` (the JSON text, at most 2 MB), `kind` (`program` or `function`) and `java_lists` (`array`, `arraylist` or `either`; `array` when missing, ignored for a program). It needs no AI key, takes the person's AI slot like a wizard run (429 `busy`), and runs the decode, repairs, checks and draft creation a run without review runs. 201 `{"problem_id": 1}`. 400 `invalid_answer` carries `problems`, one line per fault, with the field named; an answer holding a string shaped like a provider key (`sk-`, `gsk_`, `AIza` then a long run of key characters) is refused the same way without echoing it. A body over 4 MB or an answer over 2 MB is 413 `answer_too_large`. The draft has origin `ai` and the `ai draft` tag, so a contest refuses it until a person saves it. The body and the decoder's text are never logged.

`POST /api/admin/ai/answers/open` (admin and owner) opens a saved answer file or pasted text for the review screen and writes nothing. `text` is the file's text or pasted text. When its top-level object has a `format` key it is a wrapper, decoded strictly (an unknown field is refused) with `format` `podium-ai-answer`, `version` 1, `kind`, `java_lists` and `answer`; any other text is a bare answer and needs `kind` (`program` or `function`; `java_lists` as for `/drafts`). It runs the decode, repairs and checks of a run. 200 returns the answer text, `kind`, `java_lists`, `repairs` and `reasons`; an answer that does not parse or fails the checks still returns 200 with `reasons`, so it can be corrected. 400 `invalid_answer_file` carries `problems` for a bad wrapper, or for an answer holding a key-shaped string (not echoed). A body over 4 MB or an answer over 2 MB is 413 `answer_too_large`. The body and the answer text are never logged.
