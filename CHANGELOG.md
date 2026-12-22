# Changelog

Dated entries per release. Unreleased work is listed at the top.

Releases are numbered from `v2.0.0`. The builds before it were never released; these entries call them v1.0 (first called v1), v1.1 (v2), v1.2 (v3), v1.3 (v4) and v1.4 (v4.01). Decision ids (`V3-n`, `V4-n`) and migration file names keep the old names.

## v3.0.0 Sheru (2026-12-22)

v3.0.0 Sheru adds Safe Exam Browser (SEB) mode, a reworked staff Exam dashboard, and a voluntary student Finish exam action. It adds additive migration `0025_v300_seb` and keeps judge protocol 4: see "Upgrading to v3.0.0" in `docs/OPERATIONS.md`. Because the previous release refuses a database that records `0025_v300_seb`, rolling back past the upgrade restores the pre-upgrade database backup and loses data written since.

- Organisers choose Safe Exam Browser inside the Exam options section ("Where students sit it": browser with full screen tracking or Safe Exam Browser); requiring SEB sets exam mode on, hides browser-only full screen exit options, and the server refuses SEB with exam mode off. SEB options can change until the contest starts (block virtual machines, allow a second screen, allow copy and paste with other apps; spell check and zoom are always off), and organisers can download the contest file to share with a student. Students get no file download: they open a one-use `sebs://` link from their run password panel.
- Students make a one-use run password in their normal browser and sign in with it inside Safe Exam Browser. That session reaches only that contest's student exam routes (including standings and clarifications) and the student's own submission and run details for that contest. A relaunch needs a new run password.
- Student SEB screens show one state per screen with one action: in the normal browser, not started shows "Open in Safe Exam Browser" with no honour code or browser Start button; during a running exam it shows "Rejoin in Safe Exam Browser" with remaining reconnects ("N of M reconnects left", or "Ask room staff" at 0 left) instead of the workspace; after Finish exam, at time up, contest over or an ended attempt it shows Done in the browser and "Leave Safe Exam Browser" inside SEB. A used or expired link says so and tells the student to make a new run password.
- Leaving SEB mid-exam uses SEB's own quit icon with the master code typed by staff (no per-student exit PIN, and no Leave button during an exam or SEB contest). Students who are completely done can choose **Finish exam** in the problem rail (confirmed in a dialog), which permanently closes further submissions, logs `exam_finished`, shows **Finished** on the staff Exam page (with **Let back in** still available in the row's More menu for misclicks), and unlocks plain **Leave Safe Exam Browser** through the contest's quit URL, which is unreachable before then.
- Every relaunch during the exam uses one reconnect (default 2), except after a server restart, and raises a relaunch flag. At none left the student sees Ask room staff and staff can give one more.
- Staff Exam dashboard: top state line with an Organiser sheet button and a Contest controls menu (Turn off SEB for everyone with a reason and other contest-wide controls); a Needs attention strip (reconnects at 0, signal lost, never signed in after 10 minutes, flags waiting) with a polite live count; one Students table sorted needs-attention first with filter chips, search, reconnects left, exits, pending flags, run password reveal (60 s countdown, Hide button, logged), browser mode for one student with a reason, one primary action by state and a More menu; one merged Flags table in plain staff copy; one live refresh source (SSE plus one 15 s fallback timer). Non-exam SEB table removed.
- A printable organiser sheet with the master code, the outage steps and the crash steps. Opening it is logged, and only the organiser sheet shows the master code. Generated master codes are 12 characters in groups of 4 from the unambiguous alphabet (A to Z and 2 to 9 without 0, 1, I or O); organisers may set a custom master code of at least 10 characters before the first file download or student file fetch, when it freezes. Before a SEB contest starts, the Exam page also asks staff to confirm in one click that they have the master code, with a link to the organiser sheet (logged as `seb_master_confirmed`).
- Deep release review fixes: request, error and panic logs hide the file token; parallel wrong run passwords for one account meet the delay ladder; unattributed key flags from the public sign-in page are limited to one per client in the quiet window; file link errors answer 403, 404, 410 or 500 as they should; the sign-in email lookup uses the index; scoped SEB sessions reach own-contest submission and run detail, standings and clarifications while keeping other contests at 403; SEB streams are ignored by the normal-browser second-session check and counted separately from normal tabs against `MaxPerUser`; SEB login and file routes require the contest to be published and not archived and refuse actively banned students; the public file route is rate limited per network address before database writes and caps failed fetch rows per student and per contest; `forget-user` deletes the user's `seb_*` rows and clears their unused run passwords and file tokens; inside Safe Exam Browser, browser full-screen prompts, covers, side-panel checks and full-screen exit counting are skipped while dev tools signs, single-window claims and the ended dialog with plain exit remain active; frontend hardening covers SEBExitPanel retry fallback, SEBLogin session error handling, Needs attention reveal and jump links clearing active table filters, SEB banned/error back-link removal, `.input` and error aria attributes on SEB inputs, SEBRunPanel refresh error reporting, SEB audit log formatting (`seb_settings`, `seb_run_password_reveal`, `seb_file_download`, `seb_master_confirmed`, `exam_finished`), per-student busy tracking and unmount timer cleanup in SEBStaffPanel, and updated SEBSheet copy with retry and `MonoDigits`.
- Judge selftest: the 2 GB memory bomb gets 5 s instead of 1 s, so a server whose idle memory is slow on first use no longer reports a false failure. It must still end with a memory limit verdict; student limits are unchanged.
- Migration `0025_v300_seb` (no new environment variables).
- Known limits: the master code can quit SEB or unlock a relaunch and Podium only flags that; a web page and SEB cannot stop an AI that reads the screen from another device or camera; second screen and virtual machine blocking are not verified on real hardware; the live connection state is in server memory, so a restart forgets it.

## v2.2.7 (2026-12-17)

v2.2.7 hardens exam integrity (unselectable statement text, statement unmounting under exam covers, side-panel suspicious flags with staff review and live `panel_mode`), applies internal security audit fixes, adds a `javac` AppCDS class archive, and fixes false Litestream bucket-unreachable alerts. It adds additive migration `0024_v227_flags` and keeps judge protocol 4: see "Upgrading to v2.2.7" in `docs/OPERATIONS.md`. Because the previous release refuses a database that records `0024_v227_flags`, rolling back past the upgrade restores the pre-upgrade database backup and loses data written since.

### Exam integrity

- Unselectable statement text: "Block selecting and copying the statement" (formerly "Block copy out of the statement") makes the statement and examples unselectable during the contest (blocks normal browser selection, copy, cut, drag and right-click menus) while keeping real text for screen readers, page zoom and browser find. Every existing contest with `block_copy` on gains unselectable text; exam mode always turns it on. After the contest ends (practice), the statement selects normally.
- Statement hiding under covers: every active exam cover (`ended`, `other`, `fullscreen`, `panel`, `switched`) unmounts the problem statement from the DOM until the student returns to the exam; in `cover` mode, raw narrowing hides the statement immediately during the 1 s settle window.
- Side panel check and suspicious flags (migration `0024_v227_flags`): a browser side panel left open in full screen (including one opened before entering full screen) posts a suspicious flag (`side_panel`) with viewport and screen dimensions after 1 s instead of counting an exit or ending the attempt (capped at 5 flags per student per contest and 1 per 10 s; ignored for exempt students or when `panel_mode` is `off`).
- Live staff controls and review: each exam contest has a live **Side panel check** (`panel_mode`: `flag` default "Flag for review", `cover` "Block and flag", or `off` "Off") and an **Incoming flags** rule (`flag_policy`: `review` default "Review each flag", `approve` "Approve automatically", or `decline` "Disagree automatically"), both editable after start and delivered live to students over SSE `contest` events. On the **Exam** tab under **Suspicious flags**, organisers, admins and the owner review pending flags (`Approve flag` / `Disagree with flag` with a 10 to 500 character reason), while only admins and the owner can **Edit review** on reviewed or auto-triaged rows. Flags are retained for 180 days, removed on account forget, and included (without staff reasons, reviewer ids or `auto`) in personal data exports.
- Exam rules screen: non-exempt students now see a side panel rule when `panel_mode` is `flag` or `cover`, telling them to close Gemini and any other assistant panel or window before starting.
- Student first-load bundle: 119.88 kB gzip of the 120 kB budget.
- Known limits:
  - The 0.95 aspect-ratio threshold is provisional until validated on BYOD student laptops in a mock exam (default `panel_mode = 'flag'` never blocks students).
  - Docking DevTools at the bottom alongside a side panel can bring the aspect ratio back above 0.95.
  - A floating assistant window (such as Gemini in floating mode) that sits over the page without taking focus or changing viewport size cannot be detected by a web page.
  - An embedded proctored-exam notice is treated as untrusted prompt injection by Gemini in Chrome and is not shipped.
  - The statement scroll position resets when returning from an exam cover.
  - Students who use select-to-speak lose it on the statement while `block_copy` is on (screen readers are unaffected); Exempt lifts full screen and side panel checks only, not unselectable text; unselectable text does not stop a photo, a screenshot, typing the text out, DevTools, or Gemini reading a shared tab (no Chrome policy reaches students' own laptops).

### Security

Fixes found by an internal security audit:

- Updated Go toolchain to `1.27.5` and updated dev npm dependencies (`minimatch`, and `vite` to 8.3.8 for a critical dev-server advisory, GHSA-p4f5-76q4-ffq7) so `govulncheck` and `npm audit` report zero findings.
- Raised `podium-judge.service` `LimitNOFILE` to `65536` and added a 1,500-nested-directory case to the hostile suite.
- Disabled `io_uring` via `/etc/sysctl.d/91-podium-isolate.conf` (`kernel.io_uring_disabled = 2`, applied on install and upgrade), reported `io_uring_disabled` and `apparmor_restrict_unprivileged_userns` in `install.sh verify`, and added `io_uring_setup` and `unshare(CLONE_NEWUSER)` hostile cases.
- Verified isolate mounts a private per-run `/dev/shm` tmpfs and added a two-run `/dev/shm` isolation check to the hostile suite.
- Lowered the compiled-artifact limit from 64 MB to 16 MB, returning a compile error ("The compiled program is larger than 16 MB.") before copying files out of the compile box, with a 60 MB hostile case.
- Hardened custom-checker box cleanup (`RunChecker`) to mark broken boxes and wrap box-init failures consistently with `Compile` and `Execute`.
- Updated the hostile host-file check from mode-0640 `/etc/shadow` to world-readable `/etc/hostname`, `/etc/passwd`, `/proc/1/environ` and `/var/lib/podium`.
- Required a live admin acceptance of the current content hash for all `origin = 'ai'` problems in battles, regardless of later organiser edits.
- Removed the per-IP rate limit on `/api/auth/google/start`, checked the sealed flow cookie and state before limiting callbacks, and capped concurrent outbound Google token exchanges at 20 so one client behind campus NAT cannot block sign-in for other students.
- Hardened `podium-restore` to drop privileges to `podium` after reading root-only env files and fetching offsite bytes, and to refuse offsite archives containing symlink or hardlink members.
- Filtered reviewer self-signals out of the integrity `pairs.csv` download to match the UI and API contract.
- Wrapped the AI wizard background goroutine in `safego` panic recovery so an unexpected panic fails the run cleanly and releases the AI slot instead of crashing the server.
- Bounded KaTeX rendering with `maxSize: 40` and `maxExpand: 500`.
- Added Caddy global timeouts (`read_header 10s`, `read_body 2m`, `idle 2m`, no write timeout for SSE), scoped `33MB` request body limits to pack uploads (`5MB` for AI answer reviews, `1MB` for all other routes), and applied Caddyfile updates during `install.sh upgrade`.
- Expanded `.gitignore` to ignore `*.env` (keeping `!*.env.example`), SSH private keys, `*.age`, and service-account credential files.
- Restricted adding or removing contest organisers to the contest's creator, admins and the owner; other listed organisers see the list read-only.
- Known limits and accepted risks: organisers are trusted staff across the whole problem bank; offsite backups rely on the bucket provider's server-side encryption without client-side archive encryption; kept sessions have no absolute lifetime cap beyond sliding idle expiry; remaining low and informational audit items are deferred to future releases (PF-31 to PF-37 and PF-15).

### Java class archive

- `PODIUM_JUDGE_JAVA_CDS` (default `on`): `podium-judge cds build` (called automatically by `deploy/install.sh` on install and upgrade) builds a root-owned `javac` AppCDS archive at `/usr/local/lib/podium-java-cds/javac.jsa`, mounted read-only with `noexec` into Java 21 compiles and verified by `podium-judge selftest` and judge startup (`Java CDS on`, `Java CDS off`, or `Java CDS off: archive unusable, run sudo podium-judge cds build`).
- Measured in WSL2 Ubuntu 24.04 inside isolate (not production; OpenJDK 21.0.13.1, AMD Ryzen 7 7735HS): archive 10.9 MB (build 1.25 s, 110.4 MB peak RSS), single Java compile median fell 32.05 percent (427.50 ms to 290.50 ms; p95 453.00 ms to 310.00 ms; peak isolate `CgMemKB` 41.2 MB to 38.6 MB), 4-way queued `lock_wait + compile_wall` p95 fell 30.80 percent (961.00 ms to 665.00 ms), and all compiled `.class` files were byte-identical. Production baseline before this change: 657 to 666 ms idle `calibrate` Java 21 compile row (v2.2.5 and v2.2.6 ship logs) and 999 to 1,392 ms live `javac` under load (`job timing`, 2026-12-08).
- Known limits: rebuild with `sudo podium-judge cds build` after a manual OpenJDK upgrade (OpenJDK 21 is on `apt-mark hold` on production); a damaged archive falls back silently to normal compiles with no warning leaked to student compile output; cross-JDK build mismatch behaviour was not directly executed with a second unpacked OpenJDK 21 package (`[ASSUMPTION]` same JVM header rejection and silent fallback as a damaged archive).

### Operations

- Fixed: `podium-check` raised a false "bucket unreachable" alert about every other night, resolved 15 minutes later. B2 answered its S3 list v1 call with an empty truncated page, because the Litestream folder holds thousands of hidden (deleted, kept 7 days) files, and rclone stops on such a page. The check now lists the Litestream bucket with list v2. `tools/b2-calls-test.sh` covers it with the fake S3 answering v1 the way B2 does.
- Known limit: the offsite bucket listing still uses v1; it has few deleted files.
- CI: the race-detector job hit Go's 10-minute per-package limit on GitHub's 2-core runner. Go tests now copy a database migrated once per test binary (`internal/db/dbtest`) instead of running all migrations for every test, the race job is split over four runners, and check-go no longer repeats the plain test run.

## v2.2.6 (unreleased)

v2.2.6 finishes exam mode for real lab use and closes the 18 minor items deferred from the v2.2.5 review. No database migration, no new dependency, and no change to the judge binary or judge protocol.

- Fixed: exam mode now counts switching to a windowed app over full screen (PF-28). Losing window focus for more than 300 ms counts as an exit under the same single away state as leaving full screen or hiding the page (any mix together counts once), with re-checks on `blur`, `focus`, `pointerdown` and a 1 s interval backstop.
- Exam rules and Do not disturb warning: non-exempt students in exam mode now see what counts as an exit and instructions to turn on Do not disturb on Windows (Windows key and N) or Focus on Mac before starting.
- Exam tab in the contest header: exam contests now show an Exam tab after Results on Setup, Live, Results, Similar code and Exam; the duplicate "Exam page" button on Live is removed.
- Per-student exits allowed: Let back in now accepts 0 to 20 exits allowed (default 1), and open non-exempt attempts have a "Change exits allowed" action (`PUT /api/admin/contests/{id}/exam/{user}/allowance`) from exits already used to 20 without resetting the count. Reset exits now appears whenever exits used is above 0 or exits allowed differs from the contest limit.
- Exam client hardening: `closeWindow()` clears the window id and `claimWindow()` waits for `windowReady` so rechecks never send a stale or empty id; `ContestPage` holds the workspace behind a "Loading the exam" status until the lazy exam layer loads; `exam_let_back` over SSE clears `prevExamEnded` so the coalesced contest refetch does not remount the workspace twice.
- Deploy and rollback fixes: both rollback branches in `deploy/install.sh` now share `stop_for_rollback` and `start_after_rollback` (stopping Litestream before restoring units and only starting Litestream when configured); `db_group_rw` now runs with `set -e` so `finish_upgrade` catches permission failures while bare callers use `db_group_rw_warn`; `docs/OPERATIONS.md` matches the upgrade success order.
- Backend fixes: `auth.OnBanned` returns a post-commit callback so `battles.OnBanned` pushes live lobby updates once the ban commits; personal data exports now include the student's own battle drafts; `battles.Players` bulk-queries live bans through `auth.BlockedAmong`; `ClaimWindow` returns `ErrBanned` (403 `banned`) and `ErrContestOver` (403 `contest_over`) when the attempt is not open; contest ban lift audit trims the reason; `battles.SetName` passes non-`ErrNoRows` database errors through; tag removal falls back to the first non-empty field error.
- Frontend polish: added missing site and contest audit action labels and summaries (`ban_made`, `ban_lifted`, `problem_accepted`, `problem_acceptance_withdrawn`, `problem_tags_removed`, `ban`, `ban_lifted`, `exam_allowance`, `unlimited_submissions`); accepting an AI draft refreshes the battle pool and trims the reason, and removing a tag prunes non-addable ids from selection; `/battles` passes the timed ban note to the refusal screen; Dialog header Close is disabled while busy; Bans tab uses `MonoDigits` for timestamps and scope-specific Lift ban copy.
- Student first-load bundle: 119.27 kB gzip of the 120 kB budget.
- Known limits:
  - Notifications cannot be blocked from a web page, only warned about.
  - A clicked notification, a browser prompt, the address bar or dev tools taking focus for more than 300 ms counts as an exit.
  - Exits are reported by the page, so a modified client can hide them.

## v2.2.5 (unreleased)

v2.2.5 adds AI draft acceptance without review, bulk tag removal, unlimited contest submissions, staff participation in battles, unified bans, exam mode with a staff Exam page, and read-only personal data export. It adds migrations `0020_v225_acceptance`, `0021_v225_unlimited`, `0022_v225_bans` and `0023_v225_exam`, and keeps judge protocol 4: see "Upgrading to v2.2.5" in `docs/OPERATIONS.md`. The previous release refuses a database that records 0020 to 0023, so a rollback restores the pre-upgrade backup and loses everything written since.

- Fixed: migration rehearsals use the backup's own `tests/` folder, so the live folder's 12-hour cleanup does not cause false missing-file reports (PF-22).
- AI draft acceptance without review. Battles now allow an AI draft only when it has been reviewed (the `ai draft` tag is gone) or holds a live acceptance. Admins and owners can bulk-accept validated AI drafts in the bank with a reason (10 to 500 characters) and withdraw an acceptance from the problem editor; every action is audited. Acceptance never clears the `ai draft` tag, shows one badge ("AI draft, accepted without review"), passes both contest AI checks with no extra per-contest reason, and is automatically withdrawn if judged content changes (editing content back does not revive it). One shared `problems.IsAIDraft` helper checks case and whitespace variants across contests, battles, acceptance and bulk tag removal.
- No-gap upgrade accept window. `podium-server battle-ai-drafts` lists drafts on a backup copy that would leave battles, and `install.sh upgrade` accepts optional `--accept-ai-drafts`, `--accept-reason` and `--accept-by` flags that validate the ids file before step 1, stop `podium-backup.timer`, Litestream and `podium-server`, migrate and accept under an exclusive SQLite lock (`db.OpenExclusive`), verify the battle pool, and restart every unit cleanly. `install.sh upgrade-finish` resumes a stopped upgrade, and same-schema rollback now restarts Litestream and `podium-backup.timer` too.
- Bulk tag removal. On the Problems page, staff can remove a tag from up to 500 problems at once (`POST /api/admin/problems/tags/remove`). The server refuses every case and spacing variant of `ai draft` (`422 ai_draft_tag`) so bulk edits cannot bypass review.
- Unlimited contest submissions. Organisers can turn on unlimited submissions per problem in the contest editor (`contests.unlimited_submissions`, editable before or during a contest), requiring a minimum wait of at least 10 seconds between any two submissions of that student across all problems in the contest.
- Staff in battles. Organisers, admins and owners now receive battle names, play rated battles and appear on the battle leaderboard like students. Account forget removes battle records atomically through an `auth.OnForget` hook.
- Unified bans. Migration `0022_v225_bans` adds one `bans` table with scopes `site`, `contests`, `contest` and `battles`, optional end date and a required staff reason (never sent to students), and copies existing `battle_blocks` rows into `battles` bans; the old `PUT`/`DELETE /api/admin/battles/blocks/{user}` routes are removed. Organisers can ban students from contests they organise, admins can ban students in any scope, and only the owner can ban staff. A `site` ban is refused in session authentication (including event streams), a `battles` or `site` ban removes the person from battle waiting rooms inside the same transaction, and every ban and lift is audited. Managed from the Dashboard's Bans tab and each contest's Console.
- Exam mode and the staff Exam page. Organisers can enable exam mode before a contest starts, set an exit limit (default 3, range 0 to 20) and choose whether passing the limit ends the attempt (`end`) or only records exits (`record`, switchable before or during the contest). Students see an exam rules screen before starting, work in full screen with paste and dev tools shortcuts blocked, and are limited to one active browser window at a time (explicit takeover with `X-Exam-Window` enforced inside the `Submit` and `Run` transactions; reconnects keep the window). Leaving full screen or switching to another desktop, tab or window counts as one exit (both at once count once) and shows the exam cover with the running clock and exits left until the student returns. Passing the limit in `end` mode ends the attempt in the same transaction as the exit, and `Submit`/`Run` recheck bans, early end and active window inside their immediate transaction. On the contest's Exam page (`/admin/contests/{id}/exam`), organisers, admins and owners can see every student's state (`not_started`, `in`, `ended_early`, `banned`, `finished`), exits, signs and last exit time, and undo false exits with a reason (all audited): Let back in (with optional 0 to 240 extra minutes and live SSE unlock), Reset exits, Exempt from full screen, or Switch to record only. Exam exits and signs appear in the integrity timeline.
- Personal data export. Owners (and admins when enabled by the owner on the Dashboard's Organisation tab via `export_roles`) can download a person's data from the Dashboard's People tab as JSON or a zip of CSV files (with formula-prefix neutralization) plus their submitted code, choosing which sections to include and recording a reason. Exports run inside a read-only transaction, serialized one at a time (`409 export_busy`), capped at 50 MB in memory (`413 export_too_large`), nothing stored on disk, excluding hidden tests (per-test rows for sample tests only), staff reasons, integrity signals and other people's data (other battle players appear only as a count), and audited (`personal_data_exported`) only on success.
- Budget and load check. Student first-load bundle is 118.75 kB gzip of the 120 kB budget (the exam layer and privacy copy load lazily). In WSL2 on mains power (700 students, 6 interleaved runs, three with `EXAM=1` and three with `EXAM=0`), median `max submit wait p95` was 192.7 s with exam mode against 197.0 s without (-2.2 %, within the +10 % gate), with 0 % API failures, 0 server errors and peak server heap 48 to 51 MB. Not production numbers; measured on a development laptop.
- Known limits:
  - Signs are not proof: blocked dev tools shortcuts and window takeovers are recorded as signs for human review, never as automatic violations.
  - AI use is not detected: Podium does not detect AI-written code or external devices.
  - A student who edits the page can hide an exit: exit detection and paste blocking run in the browser, so a student who modifies the client script can suppress them.
  - Staff play rated with access to hidden tests: staff participate in rated battles with no guard against problems whose hidden tests they can view (owner's choice, V225-9).
  - No automatic exit grace period yet: brief lab interruptions (notifications, sleep, projector switches) count as exits until mock-exam data shows whether a grace period is needed; staff undo false exits on the Exam page.

## v2.2.0 (unreleased)

v2.2.0 adds battles (students race each other on bank problems, with an Elo rating) and contest points (graded contests earn points that never go down), managed from one admin Ratings tab. It adds migrations `0018_v220_battles` and `0019_v220_points` and keeps judge protocol 4 and the job kinds a v2.1.1 judge claims: see "Upgrading to v2.2.0" in `docs/OPERATIONS.md`. The previous release refuses a database that records 0018 or 0019, so a rollback restores the backup taken before the upgrade and loses everything written since, contest work included.

- Fixed: a student's browser kept contest code under the contest's slug, so a new contest that reused an old slug could open problem A with the code typed in the old contest. The browser copy is now kept under the contest's id. Copies kept under the old key are no longer read and go at the next sign-out.
- Fixed: the problem editor could stay on "Not validated" after a validation had passed, until the page was reloaded. It happened when a quick judge finished a step (making outputs, or the validation) between two of the page's looks, or while the page was loading. The editor now follows every step to its result.
- Battles, for students. A Battles link shows while the owner has battles on (off after the upgrade). Each student has a battle name (first word of their name by default, or one they choose: 3 to 20 letters, digits, spaces, `_` or `-`, unique, never another person's real name, no word from a list of 48 blocked words). A student makes a room from topics, difficulty, 1 to 5 problems and 10 to 90 minutes, Rated or Unrated, and shares its 4-character code or link; up to 15 players join (the owner can lower it), and the host starts it. The battle screen is the usual workspace with a bar for the problems, the clock, live Scores, Give up and, for the host, End battle. A Submit shows only its verdict and the number of the first failing test, never a hidden test. Rooms end on time, when every player is finished, or when the host or an admin ends them; everyone then moves to the results, with places, solve times, 5-minute penalties for wrong tries on solved problems, rating changes, and why a battle did not count.
- Battle ratings. Ratings start at 1200 and follow Elo over every pair of players, with K = 32 shared across a player's opponents. A battle counts only when the host chose Rated, it ended on time or with everyone finished, and at least 2 players solved a problem; a host who ends early always makes it unrated. The same two players count half the second time within 24 hours and not at all after that. The Battles page shows the rating, the last change, the win streak, staff edits ("Adjusted by staff") and, when an admin shows it, the leaderboard.
- Contest points. An organiser chooses graded or ungraded when making a contest; it locks at the start, and every contest that started before the upgrade stays ungraded. When a graded contest is over for everyone (and revealed, if results are held), every student with at least one Submit outside practice earns 10 to 100 points by place. Points only go up: a rejudge, a late extension or a smaller field never lowers or removes an award; only an integrity exclusion removes one, and reversing it restores it. Students see their total, each award as "Best result: place p of N", and the points leaderboard when an admin shows it. Students can hide themselves from both leaderboards on their profile page.
- Organisers. The problem editor has a Battles block (Allowed in battles, topics, Save battle settings) and the bank a Battles column with eligible counts per topic. A problem is used in battles only when it is allowed with a topic, validated, and not in a contest that is still open for anyone. Adding a problem to a contest warns when it is in a running battle or was used in one in the last 30 days.
- Admins and owners. The Dashboard has a Ratings tab: every student with real name, email, battle name, rating, streak, contest points and last activity; reset a battle name, block a student from battles, view and end battles, and show or hide the two leaderboards. Owners also switch battles and points on or off, set the players per room and whether battles may start while a contest runs, and edit a rating or a points total with a reason. Admins and owners always see real names beside battle names. Every change is in the site audit.
- Exams come first. A battle Submit or Run is an ordinary judge job at the practice priority, so contest submissions and rejudges are always claimed before it. Battle data lives in its own tables, and a test fails the build if contest code names them or if any contest board, export, integrity view, retention run or queue metric changes when battle or points rows exist.
- Live updates: a room's players get one `battle_room` event with the whole table at most once a second, and the room is read again on every reconnect.
- Known limits: the battle block in the problem editor saves on its own button and is not covered by the unsaved-changes warning. The battle screen shows no note when a contest is running. Staff opening `/battles` see the battles-off page. A host who already has an open room is told so without a link to it. Names chosen before a word was added to the blocked list stay until changed or reset. The first load is 119.68 kB gzip of its 120 kB budget. The points sweep was measured at 0.35 s for 30 contests of 300 students on a development laptop, not yet on the production VM. The load test with battles ran in WSL2 on a development laptop (700 students and 75 battle players, three runs with battles and three without). Submits did not wait longer with battles (the median of the highest p95 wait was 174 s, against 192 s without). Runs that started only after the contest ended waited about 90 s longer, because battle jobs left in the queue go before them; a Run never changes a score. On the laptop test VM, the same kind of test failed its 10 % rule (13.5 % slower with battles). That VM stops for minutes at a time and is too unsteady for load tests, and none of these are production numbers.

## v2.1.1 Billota (2026-11-20)

v2.1.1 fixes what the v2.1.0 runs on the laptop test server and production showed. It was released on 2026-11-20. It adds migration `0017_v211_locked_code` and keeps judge protocol 4: see "Upgrading to v2.1.1" in `docs/OPERATIONS.md`. The previous release refuses a database that records 0017, so a rollback restores the backup taken before the upgrade and loses everything written since.

- Fixed: function problems from real AI models failed their tests because the model wrote line breaks in the locked code as `\n` text (PF-17), wrote `public class Solution` in Java, or joined generator arguments as `n=2000,k=2000`. Podium now repairs all three before checking the answer, in the wizard and in Fix with AI, and the prompt asks for the right form.
- A wizard run now has 6 minutes for its answer and its one retry, instead of 3. Edit with AI and Fix with AI keep 3 minutes. The server log records each model call's time.
- New: when a wizard run fails, or its draft's tests could not be generated, "What the AI sent back" shows the model's answer as plain text. Only the person who ran the wizard can see it, for an hour or until their next run. The key is removed from it, and it is cut at 200 KB.
- Display names keep printable characters only, so a name cannot hide or reverse text on the public board. Spaces are collapsed and names keep 80 characters. A student with an empty name is shown as "Student" and their id. Names change at each person's next sign-in.
- Fixed: an open page's live updates no longer use up a kept session's renewal, which could sign out early someone who chose to stay signed in (S1).
- Fixed: a slow precompiled header check under load no longer turns the header off until the judge restarts (S4). Only GCC's header fault does.
- The key form says that models load after the key is saved. The sign-out confirm says "kept signed in", which is true under every setting.
- Fixed: one KaTeX font was blocked by the page's font rule because it was built into the page. Fonts are now always separate files, and the build fails if one is not.
- Fixed: a long compiler line no longer widens the problem page on a phone.
- Fixed: the judge selftest and the sandbox suite no longer fail when the 100-thread Node program is stopped at its time limit. Its threads add up CPU time across cores, and a time-limit stop contains it as well as an error does (PF-19). The selftest also runs the hello worlds first.
- Known limits: a name made only of characters that print as blank (for example the Hangul filler) is kept; look-alike names are not detected. A precompiled header check that times out is tried again at the next compile that shows the header fault text.
- People list: the browser still loads every row, and shows 50 per page with Previous, Next and "Showing 1 to 50 of 700". Search and the new Role filter return to page 1. Refused sign-ins page the same way.
- Organiser dropdown: a contest's organiser box is a list of enabled organisers, admins and owners not yet on the contest (`GET /api/admin/contests/{id}/organisers/candidates`). Add organiser still sends the email. Organisers of a contest can see the names and emails of all staff in that list.
- Editor selection: selected text is now visible on the cursor's line and on locked lines, and the selection colour is raised in every editor scheme. In the paper and high-contrast themes it reaches 1.25:1 and 1.44:1 against the editor background, not 1.5:1, because more would break their text contrast rules.
- Locked code setting: a contest has a Locked code setting for function problems, `shown` (the default), `folded` or `hidden`, set under Advanced in the contest editor and audited. Folded opens the editor with both locked blocks folded. Hidden sends students no locked code and removes compiler and Run lines that quote it; staff always see everything. Hidden is out of view, not secret: a student's program can still read the file it runs in. The setting can change at any time and reaches each student at their next page load. Migration `0017_v211_locked_code.sql` adds the column.
- Review before saving: "Show me the AI's answer first" is ticked on each wizard visit. The run creates nothing and shows the answer as the model sent it, also when it failed the checks. It is edited as Fields or raw JSON, and Create draft (`POST /api/admin/ai/drafts`) makes the problem with the same repairs and checks as a run without review. No AI key is needed for that step. An answer up to 2 MB is kept; above it the page shows it cut and Create draft is disabled.
- Save and import an AI answer: Save as file downloads the answer as `podium-ai-answer.json` (no key, no account data). Admins and the owner can use Import AI answer on Problems, with a file or pasted text, to open it on the review screen (`POST /api/admin/ai/answers/open`, nothing is written until Create draft). Pasted text without the wrapper asks whether it is a program or a function.
- Add from the Problems page: tick problems, choose a contest you manage and press Add to contest (`POST /api/admin/contests/{id}/problems/add`). Problems that pass are added with the next free letter and the others are listed with a reason. If the contest is running the page says first that students will see the new problems at once. The problem editor's Add to contest uses the same route.
- Editor save guard: the contest editor sends the problem ids it loaded, and a save is refused with `problems_changed` (409) when the contest holds a problem the editor never loaded, so an open editor cannot erase problems added from the Problems page. A tab opened before the deploy is not checked.
- Known limits, part 2: compiler message text can still name a locked identifier in hidden mode, and a student who pastes a whole program there gets duplicate-definition errors located in locked code. An adversarial answer made of six-byte escapes can pass 2 MB and is shown cut. The same reviewed answer sent from two tabs makes two drafts. Reading a kept 2 MB answer allocates about 29 MB for the length of the response. A contest's organisers can see all staff names and emails in the dropdown.

## v2.1.0 Billota (2026-11-15)

v2.1.0 makes the judge faster and sized to its machine, adds Edit with AI fixes, function problems from the wizard, two more AI providers, Rewrite with AI, bringing back an earlier version of a problem, and keeping people signed in. It upgrades v2.0.2 with migration 0016 and judge protocol 4: see "Upgrading to v2.1.0" in `docs/OPERATIONS.md`.

### v2.1.0 stage A: AI edit

- Fixed: "Edit with AI" on a problem made by the wizard no longer fails with "Planned tests need a generator". The model's rewrite of `problem.yaml` used to drop the `generator:` line it had not been told about. Podium now puts back any setting the reply leaves out (generator, generator settings of each subtask, checker, samples, limits, starting code, locked code and the rest) and the draft says which ones it kept.
- Edit with AI tries a second time when the AI's first answer does not fit the problem, passing it the reasons. It never tries a second time for things a retry cannot fix: test data, a changed slug, too many files, no change.
- Edit with AI refuses a change between "whole program" and "one function" with its own message and points to Rewrite with AI.
- A refused edit says in one sentence what happened. The reasons are under "Details", and "What the AI sent back" shows the model's summary and files with a Copy button for each. This text is shown once, is never stored and never includes test data or the key.
- The edit prompt now tells the model about `generator`, `generator_args`, `tests.yaml` and to keep every key it does not mean to change. The copy-paste pack prompt is unchanged.
- Three provider messages are plainer ("The provider says too many requests were sent", no "category: content_filter", "not in the format Podium asked for" instead of "valid JSON in the requested schema").
- New Close button on the Edit with AI panel; "Draft rejected" toast.
- Known limits: Edit with AI cannot remove a setting by leaving it out of the reply (ask for the removal in the editor). A reply that sends `tests.yaml` is the only case where the generator keys are not put back. The link to Rewrite with AI in the refusal arrives with that feature.

### v2.1.0 stage B: keep me signed in

- New: the owner can keep people signed in, role by role (students, organisers, admins, the owner). Dashboard, Staying signed in tab (owners only, after Sign-in). Each role is "Nobody" (the default: signed out when the browser closes or after 12 hours, exactly as before), "Each person chooses" or "Everyone". "Sign out after" is 1 to 365 days without use, or only when they sign out (a browser keeps a cookie about 13 months at most).
- When students are on "Each person chooses" the sign-in page has a "Keep me signed in" checkbox, off by default, with "Leave this off on a lab or shared computer." Organisers, admins and the owner on "Each person chooses" get the same choice in the account menu after signing in. A tick that the person's role does not honour is told once: "Podium does not keep your account signed in, so the tick was not used."
- Switching a role to "Nobody" signs out the kept sessions of that role at once, after a confirm that says how many people and whether you are one of them. Sign-out, disabling an account and ending someone's sessions end a kept session under every setting. A role change ends the person's kept sessions.
- Every session the server ends now also forgets that session's AI provider keys. Before, only sign-out did.
- The privacy page's session row follows the setting. Migration `0016_v210_sessions.sql` adds two columns to `sessions`; existing sessions are ordinary. The previous binary refuses a database that records it: roll back by restoring the pre-upgrade backup.
- Known limits: the setting is read per role at sign-in, so the checkbox on the sign-in page shows only when students may choose; an organiser on "Each person chooses" turns it on in the account menu. "Everyone" and "Only when they sign out" are for a person's own computer; a lab computer needs "Nobody". `podium-server forget-user` (a separate process) cannot make a running server drop a key it holds; the key's own 2 hour limit does. Restarting the server in a different mode ends every session as before.

### v2.1.0 stage C: judge and security

- The judge writes one `job timing` line per submission and Run: language, compile time and cache hits, time waiting for the compile lock, box set-up and clean-up, test wall time, the slowest test against its limit, and report time. Nothing about judging changes. The fields are in `docs/OPERATIONS.md`.
- An upgrade now installs the sandbox slice drop-in (`isolate.slice.d/podium.conf`) with the judge unit, keeps both for rollback, and a rollback restores both. Before, only a fresh install put the drop-in in place. No CPU weight is set: a lower CPU share for the judge (weight 20) was measured on the test VM and not applied, because the slowest 1 percent of requests in a 700 student run got much slower (3.6 s against 0.5 s).
- `install.sh` checks the signing key of each apt repository (NodeSource, isolate, Caddy) against a fingerprint written in the script and stops when it differs. Known limit: the isolate fingerprint was taken from the key the project published on 2026-11-11; check it against the project's own site if you want to be sure.
- A request that changes something and carries the session cookie is now refused with `cross_site` when it has neither an `Origin` nor a `Sec-Fetch-Site` header. Browsers always send one, so nothing changes for people; a script that replays a cookie (for example with curl) must send `Origin` equal to the server address. The load test tools and the judge are unaffected.
- Statements: only the maths placeholders keep a `data-` attribute; any other is removed when a statement is shown.
- The contest problem picker lists an AI draft as a disabled option that says why it cannot be added: read it and save it in the editor first.
- SQLite constraint failures are recognised by the driver's error code, not by message text. This also fixes a fault in which two identical questions sent at the same moment made the second fail with an error instead of returning the first.
- Removed an unused error value and the `export` word from 29 web identifiers used only in their own file.
- Known limit: the memory cap a problem may ask for (1024 MB) equals the judge's default budget and a larger request is clamped by the runner; nothing changed. A change to the budget belongs to the judge sizing work (stage J).

### v2.1.0 stage V: frontend fixes

- Edit with AI: Accept is off while the editor has unsaved changes, with the existing line "Save or discard them first". Accepting reloads the problem and used to drop those changes. The key form inside the panel is now a level 3 heading under the panel's level 2.
- Contest editor: adding a problem now waits in the same save queue as Move and Remove, so a quick Add then Move can no longer send two saves at once. A failed load of the problem bank says so and has a Retry button; an empty bank says so with a link. A bad problem letter marks its input invalid and the message is tied to it.
- Locked code: "Add standard imports" adds only the lines the top lacks instead of replacing it. An error about one language names it (Java 21, not java21) and switches the field to it. The preview of what students see can be reached with the keyboard.
- Dashboard, AI prompts: Try again shows the loading state; a stale Preferences save says that Reload replaces what you typed.
- AI wizard intro: "solutions, a checker for the inputs and a test generator" in place of the setter words.
- Fixed a flaky student keyboard test at its cause: it reached Standings by walking backward through the code editor.
- Known limits: the audit's small items "the error banner read twice" and "a `finally` on the key save" were not changed (see the stage report): no citation was found for the first, and the key save cannot leave the form stuck because its helper never throws. The Edit with AI Close button and the "Draft rejected" toast came with stage A.

### v2.1.0 stage F: function problems from the wizard

- New: the AI wizard can write a function problem. Both ways of starting (a brief or pasted text) now ask "Students write": a whole program (the default, and exactly as before) or one function, between locked code. For a function, the AI writes the statement in words that do not depend on a language, the reference solution and brute force as C++ functions, and for C++17, Java 21, Python 3 and JavaScript the locked code, the starting code and a solution. A second choice, "In Java, students may use", picks arrays (`int[]`), ArrayList or either for Java.
- Podium runs every language on the judge before it offers it. The AI's solution must pass every test, and the untouched starting code must compile and fail at least one test, so locked code that solves the problem on its own is caught. A failing language is removed and the problem stays. The wizard page and the problem page list each language as Offered or Not offered, with the reason in plain words. If the language the reference is written in fails, nothing is removed and the draft says it cannot be validated.
- New on the problem page of a function problem: a "Languages" list with "Fix <language> with AI" for a language that is not offered and "Check <language>" for an offered one, where you paste a solution to test it. Check never changes the problem. Both work for hand-written function problems too. A pasted solution is used for the check and is not saved with the problem.
- While Podium checks a problem's languages (a few minutes), it cannot be validated, have inputs or outputs generated, have an AI edit accepted, be added to a contest or be tried outside a contest. A student in a contest that already holds the problem is not affected. After the check, everything works again.
- A wizard run for four languages now runs 7 more judge jobs: the AI's solution for each language but the reference's, and the starting code for every language. Nothing changes for operators: the jobs use the same judge, queue and sandbox.
- New in the wizard: the Java question now reads "In Java, students may use" with "int[] only", "ArrayList only" and "Either, the student picks". Either asks the AI for the base class, both starting forms and two Java solutions; Java is offered only if both solutions pass and both forms compile and fail at least one test, and the reason names the form that failed. A wizard run with this choice runs 2 more judge jobs.
- New for students: on a Java function problem whose starting code holds two forms, split by the lines `// choice: int[]` and `// choice: ArrayList<Integer>` (or `long[]` and `ArrayList<Long>`), the workspace shows "Lists in your code" above the editor from 1024 px, while the code is still an untouched starting code. Picking the other form swaps the starting code at once. After the student has typed, Reset offers "Start again with int[]", "Start again with ArrayList<Integer>" and "Keep my code". Nothing is stored about the choice; it is read from the code. A wrong override gets the hint "The function must keep its name and take int[] or ArrayList<Integer>." The problem editor says "Students choose between: int[], ArrayList<Integer>." and previews both forms. A problem without choice lines is unchanged.
- Fixed: when the AI's reference solution does not compile, the wizard page now stops at "Generating the tests" with "The tests could not be generated. Open the draft to see why." Before, it waited without end for a step the server never queued (whole program drafts in v2.0.2 had the same wait). Found on the laptop test server with a real model that wrote its locked code with `\n` in place of new lines.
- Fixed before release: on a phone, a long compiler line under "Not offered: Java" on the wizard page made the whole page scroll sideways. The line now scrolls inside its own box. The browser test uses a compiler line of real length, so it fails on every machine without the fix (it first failed only on GitHub's Linux runner).
- Known limits:
  - A check is a moment in time. After you edit a language's locked code or starting code, Validate proves only the reference's language; press Check again.
  - A function problem written or edited by hand is never checked automatically, so its languages read "Not checked yet" until you press Check. The same happens if the wizard's chain stops before the languages are run.
  - Python and JavaScript starting code is not compiled, only run.
  - A correct but slow solution is removed as too slow.
  - "Fix Java with AI" always asks for arrays. On a fix, the AI receives the statement, the reference solution, the sample tests and the failure summary, never a hidden test.

### v2.1.0 stage K: other AI providers

- The key form offers two more providers, OpenRouter and Groq, under "Other providers". They come from a fixed list in the server: nobody can type an address, so the server cannot be pointed at another host.
- Under the key field of these two the form says: "Your problem text is sent to <provider>. Free plans may keep what you send."
- Drafts, function drafts, "Fix with AI" and "Edit with AI" all work with them. The server writes the schema into the model's instructions as text, asks the host for JSON, unwraps an answer that comes in a code fence, and asks once more when an answer is unusable or cut off.
- Model ids such as `vendor/model:free` are accepted for these two hosts. OpenRouter and Groq list their models for the picker; a typed id is always allowed.
- Plain sentences for each failure: "<provider> is busy or your free limit is used up. Wait a minute and ask again, or choose another model." (429), a request that is too large for the plan (413), a refused key, no credit, and "The answer was too large to use. Ask for a smaller problem."
- The key stays in memory only, as for the three built-in providers. No new setting, no new migration.
- Known limits: stage K was tested against stand-ins only, not against the real hosts; the owner's check with one free key (one draft, one edit) is pending. Groq's key check relies on its model listing refusing a missing key, which its documentation does not state. A typed model id is not checked when the key is saved on these two hosts; a wrong id shows when you draft.

### v2.1.0 stage J: judge speed and sizing

- Changed: a job starts at once. The judge asks the server to hold an empty claim for up to 20 seconds and the server answers the moment a job is queued, closed, requeued or a paused contest resumes, instead of the judge asking again every 2 to 3 seconds. A held claim still looks at the queue every 2 seconds, so a missed signal costs what polling cost before. Judge protocol 4: install the server and the judge together (`install.sh upgrade` does); a mixed pair stops with "install the same release on both". Stopping the server ends held claims at once; stopping the judge ends a held claim a second after the stop.
- Known limit: if the judge is stopped in the instant its claim is being answered, that one job is requeued after its 60 second lease, as after a crash.
- Changed: the judge sizes itself to its machine. It runs one lane per vCPU, and sets its memory budget, the cap on all sandboxes together and the cap on its own service from the machine's memory at every start (the root pre-start step does it with `systemctl set-property --runtime`, so a resize needs no edit and a stale cap cannot survive). On the 2 GB machine nothing changes: two lanes, 1,024 MB budget, 1,100 MB cap. On 2 vCPUs with 8 GB the budget is 3,900 MB; with 4 vCPUs and 16 GB it is 4,096 MB and four lanes. This fixes a bug on any machine with room: a correct Java program on a problem with the largest memory limit (1,024 MB) could be killed by the sandbox cap, which was smaller than the 1,280 MB the run is given. The sizing table is in `docs/OPERATIONS.md`.
- Changed: `PODIUM_JUDGE_LANES` now defaults to one per vCPU instead of 2, and there is a new optional `PODIUM_JUDGE_MEMORY_BUDGET_MB`. An existing `judge.env` that says `PODIUM_JUDGE_LANES=2` keeps two lanes; empty it to follow the machine. A `judge.env` with `PODIUM_JUDGE_LANES` above the machine's vCPUs (for example 2 on a 1 vCPU machine) used to start and is now refused at start. A hand-set budget under 1,024 MB is refused. The sizing reads the machine's memory, not a container's limit: in a container set the budget by hand. A machine under 2 GB keeps the 1,024 MB budget and 1,100 MB cap, which can exceed its memory, as before. A value set by hand still wins, but the judge refuses to start, naming the variable, the value and the limit, if a lane count is above the machine's vCPUs or a budget is above half the memory less 196 MB. The start line in the journal now shows lanes, budget, the cap found on the sandbox slice and the CPU model; the judge also refuses to start if the slice's cap is smaller than its budget needs.
- Fixed: an upgrade now keeps the running pre-start step (`reset-boxes`) next to the previous binaries, and a rollback puts it back. The new step calls a `podium-judge size` command that the previous judge does not have.
- Unchanged by design: the lock that lets one g++, javac or java run at a time, each language's time factor, the compile limits, the wall-time formula and a problem's own limits are the same on every machine, so a resize does not change the conditions a verdict is judged under. A test pins them.
- Known limit: a 2 GB machine still cannot hold a Java run at the largest memory limit; resize to 4 GB or more. A resized Google Cloud E2 machine can come back on a different CPU model: run `podium-judge calibrate` after a resize and compare with the table in `docs/OPERATIONS.md`. The sizing at 4 vCPUs and 16 GB has not been measured under load on a real machine yet.
- Changed: at a contest's end, graded submissions are judged before the Runs of students whose own contest time is over (the close plus their extension, read when a lane takes a job). Before, Runs took about every other turn while the last submissions waited. A student still inside an extension keeps the old order. Practice Runs queue behind graded work. No Run is cancelled: each still finishes with its result, a little later, and the student can press Run again as soon as it does. `PODIUM_QUEUE_END_ORDER=off` brings the old order back (default `on`). With it off, practice Runs already queued keep their practice priority until they are judged. On the test VM (2 vCPUs, 8 GB, 2026-11-14) graded work drained in 69 s with it and 90 s without.

- Built with Go 1.27.4: it fixes a crash of the HTTP/1 server in Go's standard library (GO-2026-6859) that `govulncheck` reports as reachable from the server.
- Fixed: a right answer could, very rarely, be judged wrong on a problem with a custom checker (once in about 3,900 jobs on the test VM, at the end of a contest). The judge copies a compiled program into its sandbox and starts it; when the other lane started a process while that file was still open for writing, Linux refused to start it ("text file busy") and the checker's failed start was read as "wrong answer". The copy now holds the fork lock, and a checker that cannot start is never a verdict: the job fails and is judged again. The same race could have shown a correct C++ program as a runtime error. A sandbox test that failed about ten times in 1,500 runs now passes.
- Built, off, decided by measurement: batched reports. `PODIUM_JUDGE_ASYNC_REPORTS=on` makes the judge send a job's test results in the background while the next test runs, instead of waiting for the server after every test. No protocol or server change. Default off, and it stays off: on the test VM (2 vCPUs, 8 GB) report time was 0.6 percent of a job's wall time in the rush, and the rule needed 10 percent. Known limit: with it on, `report_ms` in the timing line counts time that overlaps tests.
- Added, on by default, decided by measurement: a precompiled header for `<bits/stdc++.h>`. `PODIUM_JUDGE_PCH=on` compiles student C++ with the header precompiled into `/usr/local/lib/podium-pch` (97 MB), built by `install.sh` on install and upgrade, root-owned and read-only in the sandbox. GCC falls back to the normal header whenever it cannot use it, and the judge falls back to a normal compile with one log line if the file is missing, stale or damaged; after a damaged-file fault that the judge's own one-line program confirms, it stops using the header until restarted, and a student's program that prints GCC's fault text cannot cause that. On the test VM (2 vCPUs, 8 GB, the production machine type) the compile wall of the heavy C++ programs fell from 2,797 ms to 829 ms with identical verdicts, and a 700 student load test then met the 300 ms target that v2.0.2 missed (p95 276 ms against 534 ms; the end-of-contest queue emptied in 6 minutes against 13.5; at 1,000 students the p95 was 3,192 ms against 4,612 ms and the queue emptied after 670 s against 1,296 s). `PODIUM_JUDGE_PCH=off` switches it off. After an apt upgrade of g++, run `sudo podium-judge pch build`.
- Fixed before release: with the header on, a C++ program that included `<bits/stdc++.h>` twice (a function problem's locked code and the student's or the AI's code both include it) failed to compile with "No such file or directory". GCC finds the precompiled file, may not use it for the second include, and then looks for a plain header in the same folder. The folder now also holds a one-line `bits/stdc++.h` that passes the include on to the system's header, and the judge checks it like the precompiled file. Found on the laptop test server with a real model's function draft.
- Added: the replay corpus and the comparison script for that session (`tools/loadtest/corpus`, `loadreplay`, `loadcompare`), and `subject_id` on the judge's `job timing` line. Not shipped in the release; documented in `docs/OPERATIONS.md`.

### v2.1.0 stage P: server measurement

- The server logs a `cpu sample` line every 10 s: the CPU each of the server, the judge and the sandboxes used, their memory peaks, and CPU steal, read from the control group files. It does nothing on a machine without them. How to read it: `docs/OPERATIONS.md`, "CPU profile and CPU sample line".
- `PODIUM_CPU_PROFILE` writes a CPU profile of a testing-mode run to a file. It is refused in dev and production mode and is never an HTTP endpoint.
- `PODIUM_STANDINGS_ENCODE_ONCE` (off by default) encodes a board's labels and rows once per board version. The response bytes are the same. Turn it on only if a profile on the test VM shows standings encoding near the top.
- The database refuses a write statement inside a read-only transaction with an error naming the statement kind. Statements such as `WITH ... INSERT` and `PRAGMA x = y` now take a turn at the write gate like other writes. No existing code wrote inside a read-only transaction.
- Known limits: the sampler's percentages are of one CPU and a `-1` means a reading was missing; the profile needs a restart to start and stop.

### v2.1.0 stage W: rewrite with AI

- **Rewrite with AI.** A problem's More menu has "Rewrite with AI", after "Edit with AI". It opens the AI wizard for that problem: you say what should change, and the AI writes the whole problem again with new tests. It sees the statement, settings, reference solution and sample tests, never the hidden tests. The result is an ordinary draft problem of its own; the old problem is not touched until you press Replace.
- **Replace and Keep both.** The draft carries the note "This is a rewrite of <title>." with "Replace <title> with this" and "Keep both". Replace is off until the draft has passed Validate. It asks first, then in one step keeps the current version as an archived problem named "<title> (before rewrite, <date>)", puts the rewrite on the old problem as one new revision (same id and slug, so contests and links still point at it), marks it an AI draft that needs Validate and a person's review, starts Validate, and archives the rewrite draft. To go back, restore the archived copy from the archived problems.
- **When Replace is refused.** The rewrite stays as its own problem and the page says why: a contest that is running uses the old problem, students have submitted or saved code for it, it is archived or deleted, or it changed after the rewrite began. A contest that already holds the old problem keeps the old version until "Update students now", which still refuses an AI draft nobody has reviewed.
- Known limits: the note on the draft is kept in the browser that made the rewrite, so another browser sees the draft as a plain new problem (it can still be kept as it is). Only a student's submission, Run or saved code counts as "students have used it"; an organiser trying the problem does not. The archived copy keeps the old problem's tests, solutions and validation, but not its language check results.

### v2.1.0 stage H: bring back a version

- **Earlier versions are kept.** Until now a version of a problem kept only hashes of its programs, and the test files of a version nothing pinned were deleted after a day, so the history could not be brought back. From this release each new version stores the text of its reference, brute force, validator, generator and checker, and each subtask's generator arguments. A change to generator arguments alone now makes a new version. The disk cleanup keeps the program and test files of each problem's last three versions, and of every version a contest or submission pins; a deleted problem keeps none.
- **Bring back a version.** A problem's More menu has "Version history": a list of its versions with the day and the reason, and "Bring back this version" on each version whose files were kept (the others say "This version's files were not kept, so it cannot be brought back."). It asks first and says what stays. Behind it, `GET /api/admin/problems/{id}/revisions` lists a problem's versions and says which can be brought back; `POST .../revisions/{revision}/bring-back` writes one back as a new version (title, statement, limits, checker, tests, solutions, starting code and locked code). Tags, difficulty, the generator's plan and the slug stay as they are now. The problem must pass Validate again, and Validate is queued. A contest that holds the problem keeps its version until "Update students now". It is refused while a contest that uses the problem is running, when the problem is archived, when a student has submitted, run or saved code for it, while a language check is open, and for a version whose files were not kept or that is already current. Versions made before this release cannot be brought back.
- Known limits: the list shows the newest 50 versions and no names of who made them. Whether the last three is affordable on the production disk is not counted yet: the count is a read-only query the owner runs (OPERATIONS, "Problem versions and disk use"), and above 200 MB the number kept drops to two (`GCKeepRevisions`). The judging content, statement, starting code, locked code, tests and programs equal the brought-back version's; a pack exported afterwards differs in tags, difficulty and the plan. For an AI draft whose solution changes, the mark "a person wrote the solution" is cleared.

## v2.0.2 Billota (2026-11-07)

v2.0.2 lets organisers delete a problem, write function problems (the student writes one function between locked code), and edit a problem or the AI prompts with AI, and gives students a "Problems to finish" list on /me.

It upgrades v2.0.1 with migrations 0013, 0014 and 0015. **Upgrade the judge together with the server**: a v2.0.1 judge refuses the larger source files function problems send (`install.sh upgrade` installs both from one release).

### v2.0.2 stage 0: pending fixes (2026-11-07)

- "Update students now" on an ended contest asks before it changes final scores (PF-10). When every window is over and the new revision has different subtask points, the update is refused with `409 ended_scores_change`, naming the problem and how many students' totals would change, and nothing is written. The Live tab's dialog shows that list and asks a second time; confirming sends `confirm_ended: true`, applies the update and writes one `ended_repin` row in the history of changes. An update that changes no points, and any update on a live or upcoming contest, works as before. Known limit: the count uses the submissions as judged now; a judging edit that is judged again afterwards can move scores further.
- The Live tab lists an edited problem's "Update students now" banner after the contest has closed too. It was hidden at the close, which left no way to open practice again on a changed problem in the console.
- `podium-check` says "Backblaze's daily transaction cap is used up; listings work again after midnight UTC" when B2 refuses a listing for the daily cap, instead of blaming the key, and no longer pipes an empty answer to `jq` (PF-7). `tools/install-test.sh` runs it against a fake `rclone`.
- A compatibility corpus (the three example packs and one format 3 pack with starters) and golden `ContentHash` values and export digests guard that old packs import, export and hash as before.
- Backblaze list calls (class C) no longer reach the cap on a busy day (PF-11, which absorbs PF-8). Measured with real Litestream 0.5.16 against a counting fake S3: level 1 compaction listed the bucket about 3 times every 30 s while the database was written, about 9,000 a day. `deploy/litestream.yml` now sets compaction levels to 15 minutes, 1 hour and 6 hours, about 650 a day with `podium-check` and the backup. `tools/b2-calls-test.sh` counts a simulated day and fails above 1,000. A deploy installs the file and restarts Litestream. Known limit: the load figures come from a write-load script, not a real contest; read B2's class C count after the next one.

### v2.0.2 stage A: delete a problem (2026-11-07)

- Admins and the owner can delete a problem (More, then Delete, then type the slug). An admin can delete a problem that was never used; only the owner can delete one that was used. Nobody can delete a problem while a contest holding it has not ended: the dialog names the contests.
- A delete keeps the row as a tombstone and clears its tests, solutions, checker, generator and starter code. Revisions, submissions and contest rows stay, so ended contests keep their standings, each student's code and verdicts, and the pinned statement. The problem shows there as "Deleted problem", not as a link, in the student contest page, the contest editor, Live and Results. There is no restore.
- Practice for a deleted problem closes: its workspace answers `can_submit: false` with "This problem was deleted. Your earlier submissions are still listed.", and Submit, Run and rejudge answer 409 `deleted`. The delete dialog lists the contests where practice closes, and offers Download pack and the results first.
- A deleted problem refuses every write (edit, tests, Validate, Generate, generator, Restore, import replace, export): 409 `deleted`, "This problem was deleted and cannot be changed." A setter job still waiting or running is closed with "The problem was deleted." and not retried. A contest cannot add or keep a deleted problem.
- Problems, Deleted problems (admins and the owner) lists them with who deleted each and when. The bank, with or without Show archived, skips them, and their slug is free again.
- Each delete is one transaction that writes a `problem_deleted` row to the site audit first (person, problem id, original slug, no problem text); any failure rolls everything back.
- New: `POST /api/admin/problems/{id}/delete`, `GET /api/admin/problems/{id}/delete-info`, `GET /api/admin/problems/deleted`; `deleted` on the contest problem lists and `ProblemStats`; migration `0013_v202_delete.sql`.
- Known limits: a deleted problem's blobs of a pinned revision stay on disk (ended contests must stay reproducible); `TestNoWritePathSkipsTheRevision` names Delete as the one function that clears revision-recorded columns outside `save`.
- Upgrade: migration 0013 adds three columns, and the previous binary refuses a database that records it, so rolling back means restoring the pre-upgrade backup (OPERATIONS.md).

### v2.0.2 stage U: problems to finish (2026-11-07)

- On /me, each contest whose every window is over, and which the student may still open, lists "Problems to finish": the problems where neither the contest score nor the best practice score reaches the maximum, never-tried ones included. Each links to practice, or only reads the statement when practice is off, or says "Practice closed: this problem changed after the contest". A link to the editorial shows once it is published and every window is over.
- Live, frozen, upcoming and before-the-last-window contests carry an empty list. A deleted problem is left out. A withdrawn invite gives no list. Titles are the pinned titles.
- A student whose practice is open on a problem that changed after the contest now gets 409 `practice_changed` ("This problem was changed after the contest ended, so practice for it is closed here.") instead of "Try again in a few minutes".
- New: `to_finish` and `editorial` on each row of `GET /api/me/contests`; every existing field is unchanged. No migration, no change to the board, standings or scoring.
- Known limit: one extra indexed query per entered contest on /me, not measured under load yet.

### v2.0.2 stage B: function problems (2026-11-07)

- A problem can be a function problem: the student writes only a function, and locked code before it (the locked top, common imports) and after it (the locked bottom, which reads the input, calls the function and prints the answer) makes the whole program. Each problem offers the languages it has locked code for, in any of C++17, Java 21, Python 3 and JavaScript; Java reads with `Scanner` in `public class Main` in the locked bottom and the student writes `class Solution`. Whole-program problems work exactly as before.
- The judge compiles one composed file: locked top, the student's code, locked bottom. Submit, Run, contest rejudge, Validate and output generation all compose with the problem's current locked code, which in a contest is always the pinned revision's (a changed problem refuses until "Update students now"). The reference solution and brute force are bare functions and are composed too; the validator, checker and generator stay whole programs. The submission keeps only the student's part.
- Compile errors show the student's own line numbers; a line in locked code reads "locked code, line N". Each submission keeps the locked top's line count it was judged with, so the numbers stay right after the top changes. Runtime stack traces are not rewritten, apart from the first line of a JavaScript error.
- The problem editor's Statement tab has "What students write": the whole program, or one function with a locked top and bottom per language. The mode cannot change once a student has a submission, run or draft (409 `mode_locked`); locked code can, and needs validating again, like a solution.
- Pack format 4 carries function problems (`mode: function`, `locked_top`, `locked_bottom`). Only function problems export as format 4; every other problem exports byte for byte as before (format 1, or 3 with starters). v2.0.1 refuses format 4 packs.
- Content hashes of existing problems are unchanged: the new fields join the hash only for function problems (pinned by a test against the v2.0.1 hashes).
- New example pack `problems/array-sum`, a function problem in all four languages; the sandbox suite and the load test use it.
- The judge reads program sources up to 72 KB (was 64 KB): a student's 64 KB plus a 4 KB top and a 4 KB bottom.
- Migration `0014_v202_function.sql` adds `mode`, `locked_top` and `locked_bottom` to problems and revisions and `top_lines` to submissions; rolling back means restoring the pre-upgrade backup (OPERATIONS.md).
- Known limits: locked code is a teaching aid, not an integrity control (a student can still read input or print from their own code); the AI wizard writes whole-program problems only.

### v2.0.2 stage C: locked code in the editor (2026-11-08)

- A function problem opens with the locked top above and the locked bottom below the student's code. The locked lines are muted and have no line number; the student's lines count from 1, as compiler messages do.
- An edit that touches locked text is refused with a short message. The cursor and Select all stay inside the student's code, so arrow keys never enter the locked blocks.
- Pasting a whole file that starts with the exact locked top and ends with the exact locked bottom cuts both off; the server does the same on Run and Submit, so a file is composed once. A top or bottom typed on its own stays as the student's code (a repeated import is harmless), so compiler line numbers match the editor. Anything else pasted over a locked range is refused. Replace all skips matches in locked text.
- Each locked block folds to a button, "Locked code, N lines". Under 768 px both start folded. Ctrl+K Ctrl+0 and Ctrl+K Ctrl+J fold and unfold them from the keyboard.
- Run, Submit and draft saves send only the student's code. Re-indent and "insert line above" skip locked lines.
- A compile error that points into locked code shows "Your code no longer matches the function the locked code calls. Keep the name and parameters from the starter." above the compiler output.
- The workspace answer has `mode`, `locked_top` and `locked_bottom` for the offered languages, from the pinned revision in a contest (a top edit reaches students only after "Update students now") and from the working copy otherwise.
- The problem editor has an "Add standard imports" button and a preview of what students see, joined by the editor's own join.
- Known limits: the editor and the server both match locked text exactly, so a pasted file with an edited top is refused or kept as written; Windows line ends in a pasted whole file are not matched.

### v2.0.2 stage D: AI prompts (2026-11-08)

- The Dashboard has an AI prompts tab. Admins and the owner fill the Preferences box (2,000 characters of style choices, applied to every AI-generated problem, in the wizard and in the prompt for another AI). The owner also edits the rules text of both prompts, with a diff against the active text, the fixed part and the built-in default shown read-only, a preview of the full prompt, a history with who and when, Restore this version and Reset to default.
- Versions are insert-only rows (migration `0015_v202_prompts.sql`). The active text of a kind is its newest row; a reset means the default and never brings back an older edit. A save needs no restart, never changes a wizard run in progress (the retry sees the same prompt), and is refused when the text is empty, too long, not UTF-8, looks like a key, or contains a key a session holds. Two tabs saving at once: the second is told "Someone saved a newer version" (409 `stale_version`).
- Precedence: database, then `PODIUM_AI_PROMPT_FILE`, then built-in for the wizard rules; database, then built-in for the pack rules. No new environment variable. `GET /api/admin/ai/key` reports `prompt_source` beside `custom_prompt`. Start-up logs the source of each kind.
- The prompt for another AI is split: the rules (advice, and function-problem teaching) are editable data, the limits and format stay generated. The wizard's fixed prompt now names the `<preferences>` block (new golden file `system_prompt_v2.0.2.txt`). `podium-server print-pack-prompt` prints the built-in pack rules.
- Each save, restore and reset writes a site audit row with the version id, kind and hash, never the text.
- New: `GET /api/admin/ai/prompts`, `PUT /api/admin/ai/prompts/{kind}`, `POST /api/admin/ai/prompts/{kind}/reset`.
- The prompt for another AI now teaches format 1 (a whole problem) and format 4 (a function problem), with an example pack of each (`array-max`, C++17 and Python 3). Its first line reads "pack formats 1 and 4". Both example packs are imported by a test, with and without a hostile preferences string.
- Known limits: the wizard stays whole-program (no function problems). Only a live model call shows whether edited rules still produce a usable pack; the preview and the importer are the guards.
- Upgrade: migration 0015 creates `ai_prompt_versions`; the previous binary refuses a database that records it, so rolling back means restoring the pre-upgrade backup.

### v2.0.2 stage E: AI edit of a problem (2026-11-08)

- The problem editor has "Edit with AI" in its More menu. You describe a change; the model gets the problem's pack files (statement, programs, settings, a custom checker, function problem files) but not the test data, and answers with the files it changes. The page shows what the model says it did and a line diff of each file against the current text. Nothing is saved until you press "Accept the edit"; "Reject the edit" forgets the draft.
- Accept saves the edit as one new revision, marks the problem as an AI draft (origin `ai`, the "ai draft" tag, so a contest asks before taking it), withdraws its validation and queues Validate. A contest that holds the problem keeps its pinned revision until "Update students now". Accept is refused while a contest holding the problem is running (409 `contest_running`), for a deleted problem (409 `deleted`), and when the problem changed after the draft was made (409 `changed`).
- Whatever a pack cannot carry is refused with a message: test data, a changed slug, files that are not pack files, an answer the pack parser rejects. The model uses the same in-memory key as the wizard; the key is never stored or logged. The prompt puts the fixed security text first, then the pack format with the owner's pack rules and the Preferences box, and sends the files and the instruction as data blocks.
- New: `POST /api/admin/problems/{id}/ai-edit`, `POST /api/admin/problems/{id}/ai-edit/{draft}/accept`, `DELETE /api/admin/problems/{id}/ai-edit/{draft}`. No migration, no new environment variable.
- Known limits: the model cannot delete a file or change test data, so a change that needs new tests is made in the editor. Drafts live in server memory for one hour and are lost on a restart. The edit is one model call, with no retry. Only a live model call shows how well a real model follows the pack format.

### v2.0.2 release fixes (2026-11-08)

- `podium-server check` no longer reports a deleted problem as differing from its newest revision. That report made the nightly backup drop its copies and `install.sh upgrade` refuse to run.
- "Update students now" refuses a problem edited by AI that nobody has confirmed, with the same message as adding it to a contest, and the console no longer offers that update.
- Deleting a problem also clears its locked top and bottom text.
- An AI edit reply above 2 MB is refused before it is merged. A provider error that is logged has the session's key removed from its text first, for the edit and the wizard.
- An AI edit draft stuck in "accepting" is dropped after 2 minutes instead of being kept.
- AUTHORING "Practice sets" no longer promises "Problems to finish" for a practice set: a student who never started the contest is not listed there, by design.
- The second dialog of an ended-contest update says that raised points show in scores only after "Judge again"; lowered points apply at once.
- The AI prompts tab no longer runs wider than the page when an edit is compared or a dry run is open: a long line scrolls inside its box.
- A fix to the contest page: an ended contest and a practice set now show the description ("About this contest", after the list of problems). It showed only before the start.
- A compile that ran out of time or memory is no longer cached. On a cold judge the first compile could time out and the same code then failed at once for 10 minutes; now it compiles again after the 60 second refusal. Compile errors and successes are still cached.

### v2.0.2 known limits

- Locked code is a teaching aid, not an integrity control: a student can still read input or print from their own code, and the checker and hidden tests decide the verdict.
- Raw runtime stack traces are not remapped to the student's line numbers (only compile output, and the first line of a JavaScript error).
- Windows line ends in a pasted whole file are not stripped: the locked top and bottom are matched exactly, so such a file is kept as written.
- The AI wizard stays whole-program; function problems come from the editor or from a format 4 pack.
- AI edit is one model call with no retry, and it cannot write test data.
- In Python and JavaScript a renamed function is a runtime error, so the locked-code hint does not show (C++ and Java show it).
- Restoring a deleted problem is not possible.
- A deleted problem's pinned blobs stay on disk, so ended contests stay reproducible.
- "Update students now" on an ended contest can change final scores when points differ; it asks twice.

## v2.0.1 Billota (2026-11-05)

Upgrades v2.0.0 with migrations 0010 to 0012.

### v2.0.1 release fixes (2026-11-05)

- The theme options on the profile page fit a 320 px screen: their sections no longer keep the width of the editor colour sample, which scrolls inside its own box instead (the page scrolled sideways by 1 px on Linux).
- `dialog-focus.spec.ts` waits for the Restore slug step by its exact name, so a slow runner no longer presses Escape while the first dialog's request is still running (a test fix; Escape on the slug step always worked).
- `podium-check` looks for Litestream's newest upload in `<path>/0000`, where Litestream's S3 replica keeps level 0. It listed `<path>/ltx/0`, the file replica's layout, which never exists in a bucket, so every run raised a false "Litestream behind" while replication worked. When that folder is empty the alert now names the bucket and folder where no upload was found instead of saying "over 7 days ago".
- `podium-litestream` refuses to start when `PODIUM_BACKUP_PATH` starts or ends with `/`, which would make Litestream write to keys such as `podium//0000`.

### v2.0.1 stage E: themes (2026-11-05)

- Theme and colours has three sections and a reset. **Interface**: System, the four hand-tuned themes, six presets (Nordic frost, Soft lavender, Overcast, Nordic slate, OLED black, Cosmic violet) and Custom, where you choose a background colour, an accent colour and a contrast level (standard or high), see a live preview, and read what was adjusted ("Adjusted so text stays readable"). **Editor colours**: Night (the default), Paper (a light well), Midnight, Dusk and High contrast, each with a snippet of code in its colours. **Verdict colours**: unchanged. "Reset to default" returns all three.
- A theme engine (`web/src/lib/theme-engine.ts`) derives a whole theme from three inputs and moves lightness until every D41 rule passes in both verdict sets. Verdict colours are fixed per family and never derived; there is no second accent. A property test over 2,400 seeded random inputs plus edge cases (black, white, mid greys, an accent equal to each verdict colour) proves it, so presets and custom themes are safe by construction (V201-11).
- `<html>` gets `data-family` (light or dark) and, at the high contrast level, `data-contrast`, so a preset or a custom theme gets the verdict colours, `color-scheme` and menu shadow of its family: a dark custom theme gets the dark verdicts. The four hand-tuned themes are unchanged.
- The account keeps the editor scheme and the custom theme's inputs (`users.editor_colours`, `users.theme_custom`, migration `0012_v201_theme.sql`); `PUT /api/me/preferences` checks the scheme against the five ids and the custom theme as two `#RRGGBB` colours and a contrast word, naming the field on refusal. A request that leaves the new fields out keeps the saved values. The server never derives a colour. `GET /api/me` returns both.
- `theme-init.js` stays a static file; for a preset or custom theme it applies the cached derived variables only if every name is on its allowlist and every value is a colour, else the page follows the system theme.
- The editor's selection tint now mixes from the scheme's own keyword colour, not the interface accent, so each editor scheme is checked on its own. Editor line spacing (Compact, Normal, Relaxed; the default is Normal, 1.6, was 1.55) and a blinking-cursor switch join the local editor settings and the profile page.
- Tests: `theme-engine.test.ts` (property test), `theme-contrast.test.ts` (editor schemes, presets, the family rules), `theme-init.test.ts` (hostile storage), Go tests for the preferences fields, `theme-picker.spec.ts` and a cascade test for presets and custom themes in `themes.spec.ts`. The audit visits the picker open, with a preset, with Custom and with an editor scheme.
- Upgrade: migration 0012 adds two columns, and the previous binary refuses a database that records it, so rolling back means restoring the pre-upgrade backup (OPERATIONS.md).

### v2.0.1 stage D: resizable panes (2026-11-05)

- From 1024 px every pane can be resized with the same splitter: statement and code on every workspace (before, only in a contest), editor and result, the box and its output in "Your input", and the problem editor's Write and Preview. Drag the grip, or use the keyboard: arrows move by 5 percent, Page Up and Page Down by 15, Home and End go to the ends, Enter hides the statement or the result. The Write pane, and the output in "Your input", are never hidden.
- Bigger defaults: the statement starts at 40 percent of the width (was 45 in a contest, about 46 elsewhere) and the result at 35 percent of the code column (was 40; 30 on a short laptop, unchanged). The numbers and the measurements are in the stage D calibration notes.
- "Your input" fills the result pane: the box grows with it, and a row splitter sets how much of the pane is the output. While the tab shows, the result takes 75 percent of the code column (its own remembered size), so the box shows at least 8 lines at 1280 x 800 and 5 at 1024 x 640.
- The column grip is 24 px wide (it was 12) and shows a grip icon on hover and focus. Program boxes in the problem editor (checker, generator, solutions, validator) and the statement box can be resized by height from the corner, down to about six lines.
- Editor settings has a "Reset layout" button that puts every pane back to its default size by removing the stored sizes (`podium-workspace-statement`, `podium-workspace-result`, `podium-workspace-input`, `podium-workspace-input-tab`, `podium-organiser-write`) and nothing else. The keyboard help lists the divider keys and Reset layout.
- Stored sizes are clamped to 20 to 80 percent on load, so a bad value cannot hide a pane. Under 1024 px nothing changes: panes are tabs and editing stays off.
- New: `web/tests/resize.spec.ts`; `a11y.spec.ts` covers the new splitters. `workspace.spec.ts` changed only for the new defaults (result 35, statement 40 plus one step).

### v2.0.1 stage G: audit extras (2026-11-05)

- The outside-AI prompt now starts with a line naming the release and the pack format, for example "Podium v2.0.1 pack prompt, pack format 1" (a plain dev build, which has no release, says "Podium pack prompt, pack format 1"). The panel under "Prompt for another AI" has "Download as file" next to Copy; it saves `podium-pack-prompt.txt` and says so in the same status line as Copy.
- The contest's own contact now also shows in the student contest header (an "Email organisers" link in the bar from 1024 px, and in the Menu below it), on the ended page, and on the screen a student sees when a problem is closed (not started, or time up). Nothing shows when the contact is empty. The not-invited state is unchanged: the server answers it with the same 404 as a contest that does not exist, so no contest details are given to someone who cannot see it. No API response changed.
- `make audit` runs a repeatable screen audit: every screen in `web/tests/audit/screens.ts` at 375, 768, 1024 and 1440 px in light and dark, with axe on each open dialog, an overflow check and a focus check after Escape. The report goes to `cache/audit-<date>/REPORT.md`. It is not part of CI.
- Fixes from the screen audit: a dialog closed by Escape returns focus to the button that opened it, or to the same row when a list re-rendered, never to the page body; the import dialog returns focus to Import pack; the Restore steps match, explain the slug and say that submissions, scores and results are unchanged; the archive warning names its sentence once and lists the contests; the prompt panel wraps and shows no ligatures; the contest contact field has its own group and a placeholder that cannot pass for a real address.

### v2.0.1 stage C: contacts (2026-11-05)

- The footer reads "Problems with the site? Email <address>" and sign-in "Cannot sign in? Email <address>". The Settings field is now "Site contact email" with help text; its JSON name `contact_email` is unchanged. The sign-in errors, the closed-screen line and the privacy fallback no longer call the address "the organisers'": without an address the sign-in errors say "whoever runs this site".
- Each contest has an optional `contact_email` (migration `0011_v201_contact.sql`, validated like the site contact, copied by Clone, audited). The editor shows "Contact email for this contest" under Advanced; the contest page shows "Questions about this contest? Email <address>" under Organisers, and nothing when empty.
- Students now see organiser names only: an organiser with no name is left out of `organised_by` and the line hides if none remain. Before, such an organiser's account email was shown. Staff keep the email fallback.
- The privacy notice now says to ask whoever runs this site, not the organisers, for a copy of your data or to remove your account. Contact emails with `?`, `&` or `%` are refused, so they cannot add headers to the `mailto:` links.
- Upgrade note: like 0010, the previous server refuses a database with migration 0011, so a rollback restores the pre-upgrade backup. The golden API fixtures in `web/tests/fixtures` were regenerated (`PODIUM_GOLDEN=1`) for the new field.

### v2.0.1 stage F: AI prompts (2026-11-05)

- The wizard's system prompt is split into a fixed security part and the default authoring rules. The text sent by default is unchanged byte for byte (a test compares it with the v2.0.0 text).
- New optional `PODIUM_AI_PROMPT_FILE` (server only): a UTF-8 file of at most 16 KB that replaces the authoring rules. The fixed part is always sent first. A missing, empty, oversized or non-UTF-8 file stops start-up with a message naming the variable and the path. The log says `default` or `file sha256:<12 hex>`, never the text. Rollback: remove the variable and restart.
- New `podium-server print-ai-prompt` prints the built-in rules. Admins and owners see "This site uses a custom prompt" on the wizard page (`custom_prompt` in `GET /api/admin/ai/key`).
- New `GET /api/admin/problems/pack-prompt` and a "Prompt for another AI" panel in the Import pack area: a prompt for any outside AI, built from the importer's own limits and file names, with a Copy button. A test imports the template's example pack, so a pack format change breaks the build instead of the prompt.

### v2.0.1 stage B: import conflicts (2026-11-05)

- Importing a pack whose slug is already used no longer ends in an error. The 409 now names the existing problem (`existing`, with its running and unended contests limited to those you manage and a count of the rest) and offers a free `suggested_slug`; the old advice to rename the old problem is gone.
- `POST /api/admin/problems/import` takes `on_conflict`: `rename` (with `slug`), `archive_existing` (archives the old problem and imports under its slug, in one transaction) or `replace` (saves the pack as one new revision of the existing problem; refused with 409 `problem_live` while a contest using it is running). A replace keeps submissions and contest pins on the revisions they had, and takes origin and tags from the pack, so the AI draft gate stays right.
- Problems, Import pack shows a dialog with the three choices and one button that follows the choice: Import as new, Archive and import, Replace problem.
- New problem warns when a problem with the same title already exists, with Open it (or Restore it for an archived one). Create stays enabled; the slug gets a suffix as before.

### v2.0.1 stage A: archive and restore (2026-11-05)

- Archiving a problem or a contest frees its slug: it takes `<slug>-archived-<id>` and keeps the original in the new `archived_slug` field, so a new problem or contest can use the address at once. Archiving twice changes nothing. Migration `0010_v201.sql` does the same for items already archived, and leaves one alone if its new slug is taken.
- New `POST /api/admin/problems/{id}/restore` and `POST /api/admin/contests/{id}/restore`. An empty slug gives the original back; if another item took it, the answer is 409 with `suggested_slug`, and the screen asks for a new slug with that one filled in. A restored contest is audited as `restore`.
- An archived problem's slug cannot be changed until it is restored, and its exported pack carries the original slug in `problem.yaml` and in the file name.
- The problem page now lists `open_contests` (published contests that pin the problem and have not ended, limited to those you manage) and a count of the rest. The archive dialog names them: an archived problem keeps working in a contest, but cannot be updated there until restored.
- Problems and Contests have "Show archived" with a Restore button on each archived row; the editors show Restore in the menu instead of Archive.
- Upgrade note: the previous server refuses a database with migration 0010, so a rollback restores the pre-upgrade backup (`docs/OPERATIONS.md`, "Migration 0010").

### v2.0.1 deploy fixes (2026-11-05)

- `podium-alert` reads `PODIUM_ALERT_WEBHOOK` from `/etc/podium/alert.env` when the environment does not set it, so a hand run of `podium-alert test` or `podium-check restore-proof --corrupt` sends its alert. The file is read as data, never sourced, and the error names whether the file is unreadable or the value is empty.
- `tools/sandbox-test.sh` copies the `-examples` folder into its private work folder before switching to the judge user, so problem packs in a private home folder no longer fail with `permission denied`.
- Backblaze B2 list calls (class C) stay far under the free 2,500 a day (PF-5). Litestream 0.5 listed the bucket every 15 s to clean up L0 files, up to 11,520 calls a day; `/etc/litestream.yml` now sets `l0-retention-check-interval: 1h` (48 a day). `podium-check` lists only the level 0 folder (`<path>/0000`) with one call instead of the whole replica. A normal day now uses about 150. Upgrade: install the new `/etc/litestream.yml` and restart `podium-litestream`.
- `podium-server migrate` and `check` read the test files from `/var/lib/podium/tests` when that folder exists and `PODIUM_TESTS_DIR` is not set, so a rehearsal with `sudo -u podium` no longer reports every test file missing (PF-6). `migrate` also takes `-tests`.

## v2.0.0 Billota (2026-11-04)

The first release, installed fresh on the Google Cloud VM. It carries everything below, v1.0 to v1.4.

### v1.4 contest updates (2026-11-03)

- Standings stream updates now name a version already cached for every board variant, and the refresh retries after a temporary contest or standings read failure. A stale cached version no longer suppresses the final update once all board variants reach the latest version.
- A submission retry replays the exact code and integrity data from the original attempt. The notice explains that changing the editor requires a normal Submit.
- Reconnecting to a contest refreshes the open statement. When multiple statement reads overlap, only the newest response is applied.
- An integrity check failure records its error with a fresh five-second database context and logs failures to write that result.
- Alert throttling now starts only after a successful webhook post, so a failed delivery can be retried immediately.
- A repeated identical judging progress result is now idempotent, allowing the worker to finish after a lost report response.
- Contest submissions keep the request arrival timestamp used for the open-window decision, so queue delays do not shift freeze ordering or weaken the gap rule.
- Background scheduled checks and live updates now recover from panics and log the task name and stack, allowing scheduler loops to continue.
- Contest broadcast refetches and the first polling fallback tick now use up to three seconds of jitter, and stream clock samples account for 500 ms of round-trip latency.
- Frozen standings hide the judging count from student views, and integrity shared-browser review uses a partial index over non-empty hashes.
- Contest organisers are assigned per contest. Listed organisers manage it, unlisted organisers can read its published statement and student standings, and admins and owners manage every contest. Contest events follow the same access rule, and cloning copies organisers atomically. Adding and removing an organiser is recorded in the contest's audit log.
- Invite-only contests: under Advanced, "Who can take part" can be limited to invited students. Organisers pick students from the sign-in list or paste addresses with a preview; invites can be added at any time and cannot be removed while the contest runs. Clone copies the audience and the invites.
- The contest page names its organisers below the start button.
- The footer, sign-in and privacy pages show only the contact email entered in Settings, Organisation, never the owner account's own address; with none entered they leave the contact line out.
- The deep-directory hostile program joins the sandbox suite: such a program fails its own job without requeueing it, its lane stops before claiming another student's job on the broken box, and the reset before the judge restarts heals the box.
- Standings are recomputed and announced only when a submission's judging ends, not on every claim and per-test progress report.

### Release name (2026-11-04)

- The first release is `v2.0.0`, codename Billota (V4-27, settling D236). `UPGRADES_FROM` in the `Makefile` is now `v2.0.0`, and `CODENAME` names the release. `podium-server -version` prints a `codename` line, the server logs it at start-up, and the Dashboard's Live tab shows "Release v2.0.0 Billota" to admins. `/healthz` still keeps the version from the public. The footer on every page shows the codename to everyone ("© 2026 podium Billota", from `codename` in `GET /api/auth/config`), never the version number.

### Privacy notice published (2026-11-04)

- The owner approved the privacy notice (D85), so the footer links `/privacy` and the sign-in page links "What podium records about you". The page shows the full notice with its retention table to everyone.

### Google Cloud host (2026-11-04)

- The docs describe the Google Cloud VM as the host (V4-26): the Oracle Always Free section of `docs/OPERATIONS.md` gives way to a Google Cloud rebuild procedure, and README, ARCHITECTURE, RUNBOOK and `deploy/backup.env.example` follow. The Oracle watchdog workflow and its scripts (`tools/oci-watchdog.sh`, its test and `tools/fake-oci.py`) are removed. The arm64 build stays.

### Upgrade fix (2026-11-04)

- `install.sh upgrade` could stop without a message right after the backup timer in step 5, leaving the new binaries installed and the old server running: `systemctl list-timers | head` under `pipefail` died of SIGPIPE. The timer lines no longer pipe into `head`, and `tools/install-test.sh` refuses the pattern. An upgrade that stopped this way is rolled back with `sudo /usr/local/lib/podium/install.sh rollback` before the next try.

### v1.4 judge recovery (2026-11-03)

- When isolate cannot initialise an assigned box for a non-busy reason, the judge worker leaves the job leased and exits without a Fatal report. systemd restarts it, and a root pre-start helper clears only that worker's boxes so the lease can expire and the server can requeue the job.
- `docs/OPERATIONS.md` explains the recovery and how to inspect the judge when it remains unavailable.

### Docs and the testing sign-in form (2026-11-03)

- The testing sign-in form offers Admin beside Student, Organiser and Owner, so the admin role can be tried with `make dev-test`. Messages that still read as before the role rename now say that organisers organise and that admins can act on the Dashboard too.
- The docs follow the move of the production host from Oracle Always Free to a Google Cloud VM (V4-26): `docs/OPERATIONS.md` has a "Google Cloud" section (machine, address options, backups with B2 required, the trial's end, drills on a clone with outbound traffic denied), and the README, `docs/ARCHITECTURE.md` and `docs/RUNBOOK.md` point to it. The Oracle section stays, since the arm64 build and the watchdog still ship. Status lines say where the project stands: v1.3 built, nothing tagged or deployed.

### v1.3 audit (2026-10-31)

- CI passes again: on Linux the editor's Shift+Alt+Up and Down added a cursor (the VS Code keymap follows VS Code on Linux) instead of copying the line as the shortcut table says. They copy the line on every system now.
- Built with Go 1.27.3 (11 standard-library fixes that reach net/http, crypto/tls and crypto/x509) and DOMPurify 3.4.17 (two advisories). CI now runs govulncheck and `npm audit` for the shipped packages, cancels a run a newer push replaced, and time-limits every job.
- Security: a path such as `/%5Cevil.example/` no longer redirects off the site; choosing a role on the testing sign-in form no longer changes a Google-linked person's stored role, so nothing set in testing mode outlives it; the configured owner is protected in any Gmail spelling of the address; a 42-byte zip no longer crashes the pack reader into a 500; in production the judge refuses a plain-http server address that is not loopback.
- Submit and Run stop waiting after 30 seconds without an answer and offer Retry. A retried submission the server already has still counts once, and the notice says so.
- Your contests reloads when a countdown runs out, so Upcoming turns into Live without a manual reload.
- The console says when the questions could not load instead of "No questions yet", keeps the last list, and no longer sends an open History of changes back to page one every 10 seconds.
- Leaving the window saves the draft once instead of two or three times, so the status no longer ends on "kept on this device" when the server has the code.
- Migration `0006_v4_indexes` adds four indexes (the organisers' submission feed, contests a student started, a contest's announcements, contests that pin a problem). Indexes only; an older binary refuses the newer schema, as after every migration.
- `docs/API.md` held the whole document twice since stage P; the copy is gone. Dead code from the v1.1 and v1.2 removals is deleted.
- A database made before 2026-10-30 (for example the `make dev-test` state in `/var/tmp/podium-dev`) lacks columns that were added by editing `0001_v3.sql`, and fails with "no such column: full_screen" or "stderr". Delete that state and start again; nothing installed is affected. A test now fails CI if a released migration file is edited.
- Dev tooling: `minimatch` is pinned to 11.0.3 through an override (a denial-of-service advisory reached ESLint); `npm audit` is down from 14 findings to 2 low ones in `deepmerge`, which has no fix. Nothing in the built app changed.

### v1.3 stage N: the env files (2026-10-31)

- The installer now sets the judge token for you: when `sudo ./install.sh dirs` creates `/etc/podium/server.env` and `judge.env`, it writes one random `PODIUM_JUDGE_TOKEN` into both (mode 600, owned by root) and never prints it. A re-run keeps the token already in either file. The first-run checklist and the README no longer ask you to make one; rotating it is still the three steps in docs/OPERATIONS.md. The two files keep their layout (option B, V4-11).

### v1.3 stage P: the public site (2026-10-31)

- Signed out, `/` is now a short landing page instead of a jump to sign-in: what Podium is for at this college, what students and organisers do in it, how a contest works in three lines, and "Sign in with your college Google account". Every other page still asks to sign in first.
- The landing page is also prerendered at build time (`npm run build` now runs `scripts/prerender.mjs` after Vite, about 0.9 s): `dist/landing.html` holds the page as HTML, readable with scripts off and by search engines, and the app takes over when its script loads. The server sends it for `/` to a request without a session cookie, without `noindex`; with one, the app as before. `/` is now sent `Cache-Control: private, no-store` and `Vary: Cookie`, so no cache hands one to the other. The privacy page waits for its approved text, and the 404 page names the address it was given, so neither is prerendered yet.
- The landing page has its own description, canonical link and Open Graph and Twitter tags, built from the base URL at start-up. `robots.txt` now lets search engines read `/` alone and names a new `/sitemap.xml` that lists it; every other page stays `noindex`.
- Podium has a web manifest (`site.webmanifest`: name, the paper colour, 192 and 512 px icons; display "browser", so no install prompt) and a 1200 by 630 share image (`og.png`) that the landing page names for link previews. All three are drawn from the favicon's "p" and the word-mark by `web/scripts/icons.mjs`.

### v1.3 stage M: the profile (2026-10-31)

- Your profile (`/me`, from the account menu) shows your Google picture, or your initials while it loads or when it cannot, with your name, email, role, when you joined and when you last signed in (`GET /api/me/profile`), then your theme and colours and your code editor settings: the same controls as the account menu's dialog and the editor's Settings. Only you see it. The picture is the first image in Podium and is fetched without a referrer.
- Your profile lists the contests you entered, newest first, each with its date, your score and your place (`GET /api/me/contests`). The place shows only when the standings you can see are final for it: during a freeze, and while organisers hold the reveal, it reads "Place not shown yet".

### v1.3 stage U: the UX patterns (2026-10-31)

- A screen that is slow to load shows still blocks in its shape after the same 300 ms wait: rows on Your contests, the contests list, the problem bank and the standings, a statement in the workspace. The loading sentence is still read out; nothing shimmers or moves.
- Coming back to Your contests, the problem bank or the standings shows what they last showed at once, then the fresh answer replaces it. When the refresh fails the old answer stays with "This may be out of date: the latest could not load." and Try again; a refusal (403 or 404) shows the refusal instead. These answers live only in the open tab's memory and are forgotten at sign out and whenever the session ends.
- A toast can carry one action. Removing a problem from a contest that has not started acts at once and its toast offers Undo for 8 seconds instead of asking first; Undo puts the problem back in its place and saves. Once the contest has started, removing a problem still asks first. Contests have no announcement deletion and problems no single-test removal, so the plan's other two Undo cases do not arise.
- Run and Submit name their keys on hover (Run on the examples (Ctrl+'), Submit (Ctrl+Enter), Cmd on a Mac) and to assistive technology through `aria-keyshortcuts`, read from the same shortcut table Help shows.
- On a phone with a notch or a home bar the page now uses the whole screen (`viewport-fit=cover`) and keeps the header, the footer, dialogs, the side sheets and the toasts clear of them; nothing moves on a screen without one.
- Creating a contest, a problem, an announcement or a question sends a request key, as Submit already did (migration `0005_v4_client_keys`): a double click or a retry after a lost answer makes one, and the repeat gets the first one back without telling anyone twice.

### v1.3 stage E: the editor (2026-10-31)

- A run or submission that ends in a compile error marks the lines the compiler names in the editor: a wavy underline, a shape in the gutter (a dot for an error, a triangle for a warning, a ring for a note) and the message on hover. Editing a marked line takes its mark away, and the next Run or Submit clears the rest. F8 and Shift+F8 go to the next or previous mark (in Help). A fold gutter sits beside the line numbers. `@codemirror/lint` 6.9.7, already installed under the VS Code keymap, is now a direct dependency; the editor's first open is 174.42 kB gzip of 189.

- An open submission in the workspace has Code (what was sent, read only), Compare with mine (a line diff against the editor's code now) and Use this code (which asks first, like Reset, then puts that code and its language in the editor and saves). The code comes from `GET /api/submissions/{id}`, which now carries `source` for its author only. On the contest page's history only Code shows.
- A problem can bring its own starter code per language (migration `0004_v4_starters`), written on the problem editor's Statement tab under "Starter code", folded so the tab stays short: a student with no draft opens it, and a language without one keeps Podium's starter. It is pinned like the statement, so it reaches a contest through "Update students now" (whose announcement then says so); it never unvalidates or rejudges a problem, counts as shared code in the similar-code check, and travels in packs as format 3.
- A passed example in Run opens, under "Your output and the expected one", to the program's output beside the expected one, any stderr, and Run on this input; it stays one line until opened, so a failure stays near the top.
- A Full screen button in the workspace toolbar (its title names F11, which still works) puts the whole page in full screen and back. An exam that requires full screen keeps its own request on Start and shows no button, and a code column too narrow for it leaves full screen to F11.
- Completion offers snippets for C++ (main with fast input, fastio, fori, tests, readvec, ll) and Java (main as class Main with fast input, tokens, readint, fori, tests); Tab moves between a snippet's fields.
- Shift+Alt+F re-indents the whole file, as VS Code's Format Document key does, by the language's indent rules (V4-5); it is in Help.
- `npm run size` also budgets the code editor (V4-3): what its first open downloads beyond the first load, with C++, is 171.57 kB gzip in four files; the budget is 189 kB, and the check fails when the editor chunk can no longer be found.

### v1.3 stage O: the owner dashboard (2026-10-30)

- The stored role `admin` is now `organiser` (migration `0002_v4_roles`), so a new admin role can sit between organiser and owner. Nothing changes for anyone: organisers keep every right, their sessions keep working, and site audit rows from before the migration read "organiser".
- A fourth role, admin, between organiser and owner. An admin organises like an organiser, and also reads People and the site audit, gives and removes the organiser role, and ends sessions, disables and enables students and organisers; never an admin, an owner, the configured owner or themself (403). One rule function in `auth` decides every such change; organiser live events reach admins too.
- Sign-in is decided by the list of people alone (V4-15): every account is a row of the list, and only a row that is not disabled may sign in. The allowed email domains, their Settings form and `PODIUM_ALLOWED_DOMAINS` are gone (migration `0003_v4_signin`), and with them the Google Workspace (`hd`) check; the binding to the first Google account stays. Gmail addresses match however their dots are placed, and `googlemail.com` reads as `gmail.com`. A refused address sees "Your email is not on the list for this site. Ask the organiser to add it." and is kept (the 500 most recent) for a one-click Let in. New routes import a pasted list (a dry run first), remove a person (deleted if they never signed in, otherwise disabled and signed out) and let a refused address in. Remove the `PODIUM_ALLOWED_DOMAINS` line from your `server/.env`; it is ignored.
- Settings is now the Dashboard (V4-17), at `/admin/dashboard` for admins and owners (`/admin/people` still opens it). People shows everyone on the sign-in list with three counts (on the list, signed in, never came) and a search; each row's role select offers only the roles you may give, and Remove deletes someone who never came or signs out and disables someone who did, asking first. "Add people" takes one address or a pasted list, checks it (new, already on the list, not an address), then adds with "Add N people". Refused sign-ins have Let in. Admins do not see the Organisation tab or Reset Google link. A refusal of one person's change is `403 not_allowed`, so the page shows it instead of closing.
- The site's history of changes is the Dashboard's Audit tab, for owners and admins, with the same filters; the dialog behind the Organisation tab is gone.
- Sign-in can be closed from the Dashboard's Sign-in tab (it asks first): nobody below admin starts a new session, people already signed in stay, and the sign-in page says "Sign-in is closed right now." Opening it is one press. Both are in the site audit.
- The Dashboard's Live tab shows how many people have a page open, when the judge last asked for work, the queue and its median wait, disk free and the database's size, and the newest nightly backup, reading `GET /api/admin/live` every 5 seconds while it is open and never while hidden. The server reads the backup folder from the new optional `PODIUM_BACKUP_DIR` (default `/var/backups/podium`, as in `backup.env`).
- Adding a problem to a contest no longer pulls focus back to the picker when the save ends after you moved on.
- A switch from testing mode to dev or production also disables every account that signed in only through testing mode, so a testing-mode visitor does not stay on the sign-in list.
- People History says "Made x an organiser" instead of "Changed x from none to organiser" for someone who had no account yet.
- A migration can ask to run with foreign keys off (its first line says `-- podium: foreign_keys off`), for SQLite's table rebuild; it commits only if no reference is broken, on a connection that is then thrown away.

### v1.3 stage H: site hygiene (2026-10-30)

- A path the app has no screen for answers 404 instead of 200, still showing the "Page not found" page. A Go test keeps the server's list of app paths in step with the router.
- A trailing slash redirects to the same page without it, and the v1.1 pages (`/progress`, `/notices`, `/contact`, `/integrity`) redirect home.
- The privacy notice describes v1.2 as built: no progress page, standing, rating, notices or contact form; drafts on the server, run fingerprints, the device number, similar-code decisions and extra time are named. It stays unlinked until the owner approves the text.
- Five messages now say what happened and what to do: a theme not saved to the account, a sign-out the server did not confirm, a validation that could not start for a network fault, a reveal whose board could not reload, and a Run refused for pacing while Submit counts down (the last was only spoken, never shown).
- The link crawl covers every organiser screen, and Newer, Older and Add problem say why they are disabled. A Playwright check holds every route to a title no other route uses.

### v1.2: what the final agent pilot found, second part (2026-10-30)

- A duplicated contest is titled "{title} (copy)", so two drafts no longer look the same.
- The live view's time-check announcement fills in the real minutes left, and the overview names each problem beside its letter.
- Messages' "About" starts on the problem you have open; "The contest in general" is one choice away.
- The Organisation history says what changed ("Changed the organisation's name") and names an erased account in words.
- The standings read a total's time as "at 7:17 from the start", and in testing mode an invite says to sign in with the email on the form.

### v1.2: what the final agent pilot found (2026-10-30)

- The live view measures the judge's silence at the moment the server answered and refreshes as soon as its tab shows again, so a background tab no longer says "Judge not seen" while judging works. Student view's back link opens the live view.
- Nothing said about one problem stays under the next; a refused paste shows one line that goes at the next key, Run or Submit.
- Run and Submit wait while a language change or a reset asks its question.
- A run that did not compile gives the same advice as a submission, Java's class Main included. Run results say "word" instead of "token", and a checker's comment reads "The checker said: ...".
- Changing the reference solution's language in the problem editor swaps an untouched starter for the new language's.

### v1.2 stage D: golden API fixtures (2026-10-30)

- The mini-contest acceptance test records 14 core-path responses into `web/tests/fixtures/` (`PODIUM_GOLDEN=1` rewrites them; a stale file fails `go test`). A Vitest check holds the web's API types to those files, and the mocks are typed against them.
- The types lost the fields the server never sends (`asker_name`, `honour_accepted_at`, `problem_count`, old feed fields) and now require what it always sends.

### v1.2 stage D: web tests and leftovers (2026-10-30)

- The mocked Playwright specs find elements by role, label or test id; 24 class locators remain, each a measured layout box, CodeMirror internals or the class under test (was 171).
- A Vitest case checks the editor's keymap and extensions directly (brackets, completion, wrap, find, folding).
- The sentence "This test is shown because this was a run" is gone; test names carry no plan ids.

### v1.2 stage D: handlers next to their domain (2026-10-30)

- The HTTP handlers moved out of `httpapi` into their domain packages (`auth`, `problems`, `submissions`, `contests`, `integrity`, `ai`, `jobs/judgeserver`, `ops`), with shared helpers in `httpx`. `httpapi` keeps the route table, sign-in, limits and the event stream: 1,248 lines, was 5,370. No handler queries the database directly. Routes, bodies and codes are unchanged.

### v1.2 stage D: web structure (2026-10-30)

- Every screen loads through one loader that keeps only the newest answer and stops on unmount; no screen keeps its own load state.
- Twelve unused exports and their tests deleted; long component header comments cut to one paragraph; plan ids in comments replaced by the reason in words.
- Part of the class locators in the mocked specs became role locators (171 to 138 lines).

### v1.2 stage D: server structure (2026-10-30)

- Dead code from the cuts deleted (the live contest helper, the no-reveal view option, the co-organiser branch, a duplicate audit writer, unused stream, run and worker entry points). Archiving a contest drops its cached boards.
- Test files and test names say what they test instead of the plan phase; production comments give the reason in words instead of plan ids.
- `busy` is always 429 with `Retry-After` and `retry_after_s`; a similarity check already running is `409 already_running`; a full stream cap is `503 stream_limit`.
- `TestRouteRoles` probes every route as signed out, student, organiser and owner, reading the route list from the source so a new route without a row fails.
- One scheduler runs the background jobs, with one retention pass every 12 hours; shutdown waits for a running batch before closing the database. Services take their dependencies in constructors (`cmd/podium-server/wire.go`).
- The test AI provider is only in builds made with `-tags fakeai` (`make dev`, `make dev-test`); the Anthropic client uses plain net/http and go.mod drops `anthropic-sdk-go` (indirect modules 20 to 9).
- `PODIUM_JUDGE_BOX_BASE` moves the judge's isolate boxes; start-up refuses a range that covers the self-test box.

### v1.2 stage C6: the problem editor (2026-10-30)

- The editor has three tabs, Statement, Tests and Checking, with one status line in the title row ("Validated, 5 tests, slowest 212 ms"). At 1440 px each tab of a five-test problem is under 1,200 px (the editor was 3,987).
- Validate is the one primary action until it passes, then "Add to contest" picks a draft or upcoming contest and adds the problem under the next letter. Validate makes missing expected outputs first; the Generate outputs button is gone and "Regenerate all outputs" sits in the More menu with Download pack and Archive.
- Each test has a role select (Example, Subtask N, Not in a subtask) instead of typed ranges; saving writes the same lists the server always read.
- The generator, brute force, validator and custom checker sit under "Optional extra checks" with one line each when used.
- The statement is written in the same editor as code (plain text), with Preview.
- The nav says Problems. A new problem's address is made from its title; the slug field is gone.

### v1.2 stage C7: exam options (2026-10-30)

- Setup has four exam options under Advanced, all off by default: full screen on start, count tab switches and focus loss, block paste into the editor, block copy out of the statement.
- Nothing blocks silently: before Start, and in Help's rules, one line says which measures are on. A blocked paste or copy shows a line saying so; leaving full screen offers "Return to full screen".
- When an option is on, the console's submissions feed shows what was recorded beside each submission, and the similar-code page shows a table per student. Full-screen exits are a new integrity event (`fullscreen_exit`) and a count on each submission.
- The measures apply only during a student's own contest time, not in practice or the organiser's student view. Blocking happens in the browser; the server records and counts.

### v1.2 stage C5: Results (2026-10-30)

- Results lead with one line on where the reveal stands, then Reveal (only once there is something to reveal), Similar code, Download CSV and Download JSON. Reveal asks once; nothing says "release" any more. The step-by-step reveal overlay is deleted.
- The board spans the page and one statistics table follows.
- The CSV writes the browser's local time (`?tz=`, the server's zone otherwise) and a dash for a problem not tried; the download shows a line with the file name.
- Similar code is the page's name, and strength reads in words with the reason under it ("Weak", "Short programs, identical"), the numbers in the details.

### v1.2 stage C4: Settings (2026-10-29)

- People is now Settings, for owners, with three tabs: People, Sign-in and Organisation. The tab is in the address, so a reload keeps it. At 1440 px each tab is under 1,000 px of content (the page was 2,611).
- Two roles show in words: organiser and owner. The history of changes opens from the Organisation tab.
- The first-contest checklist appears once, on the contests home, with a step to add another organiser for owners.
- The route table owns each screen's role and section; anyone a route turns away sees one forbidden page.

### v1.2 stage C3: contest setup (2026-10-29)

- Setup saves every field as it changes, with one "Saved" line in the title row and no Save button; a refused field is marked and the rest still save.
- Six inputs show: title, problems, start, length in minutes, hidden minutes at the end, languages. The rest folds under Advanced with a one-line summary. At 1440 px the page is 922 px tall (was 2,326 with 25 inputs).
- Publish stays in the title row; Duplicate and Archive sit in a More menu. Duplicate asks only for the new start.
- A contest's tabs are Setup, Live and Results, and a contest opens on the tab that fits its state, from the list too.
- The contests home shows live and next first, then one table; "Needs you" appears once a contest has run.
- Back with an unsaved change asks first, like a link. Organiser screens load through one loader that keeps only the newest answer.

### v1.2 stage C2: the console for contest day (2026-10-29)

- The console opens with one sentence on how it is going ("Live, 30 started, 1 question waiting, judge fine." or "Judge not seen for 3 minutes."), then Announce, Extend, Extra time, Pause judging, History of changes and If something goes wrong.
- Banners appear only when something needs action: an edited problem students have not got yet, tests that changed, a judge that is not taking work, judge errors.
- The overview shows how many started and, per problem, solved of attempted, with the queue. Questions sit beside the work from 1024 px; under 768 px the console is three tabs, Questions first. At 375 px it is 1,436 px tall (was 3,561).
- Questions: a standard answer fills an editable box, "Everyone" says what students will see, and the tab title carries the count of questions waiting.
- Extend, Extra time and Announce are dialogs that say the contest has ended after the end; the server refuses to extend a closed contest (409 `contest_ended`). Pause, resume, end now and judge again all confirm the same way.
- Student view shows the problems and the board as students see them, without the honour code or a start button (`?as=student` on standings for organisers). Results say whether the board shown is live or the students' board.
- `docs/RUNBOOK.md` has "If something goes wrong": the judge stalled, the VM is gone, sign-in is down. The console shows the same steps.
- Every page in a tab shares one event stream.

### v1.2 stage C1: the cuts (2026-10-29)

- Removed with their columns, routes and tests: per-student start windows, exam feedback, best single submission scoring, the switch to stop judging at a failed example (it always stops), the roster and its CSV (the allowed domains decide who takes part), and typed slugs (the address is made from the title on create and on duplicate, numbered when taken, and never changes).
- The Students page and the AI settings page are gone. The key form lives in the AI wizard ("Change key or model"), and "Forget key" is in the account menu for organisers.
- A contest's tabs are Settings, Console and Results. "Similar code" on Results after the end opens the similarity page.
- Results offer one "Reveal" button that shows students the full board; the step-by-step reveal and the editorial editor are hidden.
- `forget-user` no longer erases roster rows; an address with no account is refused. Routes: 104 to 101.

### v1.2 stage B: what the agent pilot found (2026-10-29)

- A save waiting to reach the server reads "Saved on this device"; only a failed save is a warning.
- Opening a contest again opens the problem left open last on this device.
- Under 1024 px the result area is the submissions alone, without Run and Your input tabs.
- The runtime error line names numbers too big for their type; the Java hints say when the class must be called Main and when to use long.
- A passing example still shows what the program printed to stderr.
- "You have problem X open" shows only while the question's topic is general.
- C++ and Java suggest their keywords as well as words already in the file.

### v1.2 stage B6: the contest bar (2026-10-29)

- From 1024 px a contest problem replaces the site header and the left rail with one bar: Leave, the contest's title, the letters with their scores (scrolling sideways past six, the open one kept in view, a dot on a letter whose statement changed), the clock, Messages with its count, Standings and Help.
- Leave asks while the contest is live: "Your code is saved. The clock keeps running while you are away."
- "Hide statement" gives the editor the whole width, and a column splitter between the statement and the code sets their shares (arrows, Page Up and Down, Home, End, or drag), kept on this device.
- The rail's per-problem list is gone from contests; the organiser's try page keeps its single-problem rail.

### v1.2 stage B4: the phone row (2026-10-29)

- Under 1024 px a contest problem drops the site header for one sticky row: each problem's letter and score, the clock, and a Menu with Standings, Messages, Help and Leave. The Problem, Code and Result tabs follow, then the title and the statement at once (the title sits about 110 px down at 375 px, was 450).
- Phones and tablets read code but do not write it (V3-14, owner answer 2): the editor is read-only with no on-screen keyboard, the Code tab says "Use a computer to edit, run or submit.", and Run and Submit are not offered under 1024 px.

### v1.2 stage B3: standings and messages as panels (2026-10-29)

- During a contest Standings opens as a panel over the editor column; Escape closes it and the problem stays. The standings page remains for after the end.
- Messages opens as the same kind of panel, the messages first and "Ask a question" last. The topic starts on "The contest in general" and says which problem is open. Questions stay open in practice after the end (the server now accepts them while practice is open).
- Students read "Results from 13:51 are hidden until the end." and "You are 7th of 28 so far", never "frozen"; the legend says the time is when the total was reached, from the start. The rail's Rules is Help.
- Every dialog is built on one `Dialog` component: focus returns to the control that opened it, or to the page heading when that control is gone. The account menu closes when it opens Theme or Help. After Start, focus lands on the problem's heading.

### v1.2 stage B2: the result tabs and the one Workspace split (2026-10-29)

- The result area is three fixed tabs: Run, Submissions (with a count) and Your input. Run on the examples selects Run, Submit selects Submissions, a run on your own input stays on Your input; nothing swaps silently and Run and Submit keep focus. Your input holds the box with its own Run and that run's result; "Run on this input" on a failing example fills it and switches there. A submission that failed on an example offers "Run to see your output".
- The compiler output starts with one line naming the first error and its line ("Line 12: expected ';' before 'return'"), a button to jump there.
- `Workspace.svelte` went from about 2,000 lines to 566: the code and its saving in `lib/draft.svelte.ts`, submitting, running and the tabs in `lib/judging.svelte.ts`, and the grid, rail, title, sticky strip, toolbar, status line and result pane in `components/workspace/`; `Tabs` and `Splitter` are shared components.
- A 401 from any request signs the page out in one place (`lib/api.ts`); the 19 copies of that code in the screens are gone.

### v1.2 stage B5: before the start and after the end (2026-10-29)

- Before the start: the countdown, three facts (length, languages, wait between submissions), the honour code and "I agree, start the contest", all in the first screen on a phone. The full rules and how Run and Submit work moved to Help ("Read the rules and how Run and Submit work", or "?"); the example verdict and the "How the workspace works" panel are gone.
- After the end: the place and score, then one list of problems, each with its score, opening to "Open" and the student's own submissions; the problem with the newest submission opens by itself. The separate score table, "Review" and "Practise" are gone. Messages are folded under the result.

### v1.2 stage B1: the editor and its surroundings (2026-10-29)

- The editor takes the VS Code keys (`@replit/codemirror-vscode-keymap`, V3-13) plus the few it leaves out: insert a line above, scroll without moving the cursor, grow and shrink the selection, F3 and Ctrl+H, and Alt+C, Alt+W, Alt+R in the find box. Find and replace, auto-closed brackets and quotes, completion (words from the file for C++ and Java), multiple cursors (Alt+Click, Ctrl+Alt+Up and Down, Shift+Alt+drag for a box), folding, word wrap and tab size 2 or 4. Podium's Ctrl+Enter and Ctrl+' still win. Escape closes a completion list only while one is shown, so Escape then Tab always leaves the editor.
- One Help dialog, opened by "?", the footer, the account menu and the contest's Rules: the rules, Run and Submit in two lines, then every shortcut. The shortcut table in `web/src/lib/shortcuts.ts` is the contract; `web/tests/editor-keys.spec.ts` presses every editor row and fails on a row it has no check for. An editor key pressed outside the editor says where it works.
- Reset sits beside the language and asks "Replace your code with the starter?". Settings holds font size, tab size, word wrap and Tab moves focus. Under the editor: Saved, Saving, or "Not saved to the server, kept on this device", then "Ln 2, Col 5".
- The language chosen last is remembered per account, across problems and contests. Switching languages keeps the code typed so far for each language on this device and brings it back; over typed code the switch asks before loading the starter.
- A run shows the end of what the program printed to stderr (at most 4 KB) for each input; a submission never carries stderr. The run labels are "Example 1" and "Your input".
- Words: examples, not samples; Run, not "Run on samples"; "Your input"; "Open contest" is the one label on the pinned contest; practice reads "Practice. Your contest score is still 60 of 100."; the clock no longer carries a freeze line; the message strip offers "Dismiss all". Examples and subtasks carry their one-line meaning where a student first meets them (V3-27).
- The statement column no longer stretches the page when a statement is long (an absolutely placed hidden line escaped the scrolling pane).

### Oracle Always Free hosting (2026-10-29)

- Releases build for arm64 too (V3-28): `make release ARCH=arm64` writes `podium-<version>-arm64.tar.gz`, `MANIFEST` records `arch=`, and `install.sh` refuses a release built for another processor. On arm64 isolate 2.2.1 is built from its upstream commit with the apt package's paths, since upstream publishes no arm64 package; Litestream installs its arm64 build, pinned by SHA-256. `make sandbox-binaries ARCH=arm64` builds the sandbox suite for an ARM VM.
- `install.sh firewall` opens http and https on cloud images that ship their own iptables `REJECT` (Oracle's Ubuntu): installing ufw replaces the image's loader at the next boot, and the step removes the image's loaded `REJECT` rules now. `install.sh verify` fails when a `REJECT` still sits ahead of 80 and 443.
- Offsite nightly copy (V3-30): with `PODIUM_OFFSITE_*` set in `backup.env`, each checked nightly backup, database and test files, is streamed as `<stamp>.tar.gz` to a second bucket at another provider. The key stays in a `podium-backup` process, the script never deletes there, and a failed upload keeps the local copy and fails the unit. `podium-restore offsite` restores from it, `podium-check` alerts when its newest archive is over 36 hours old, and `tools/offsite-test.sh` rehearses both against a local stand-in bucket.
- Watchdog (`.github/workflows/watchdog.yml`, `tools/oci-watchdog.sh`): every 30 minutes it asks Oracle's API for the VM's state, starts the VM if Oracle stopped it, checks `/healthz`, and pings a heartbeat that alerts on any change and on a missed run. Requests are signed with curl and openssl, no third-party action; `tools/oci-watchdog-test.sh` checks the signatures against a local stand-in. The job is skipped until the `PODIUM_URL` variable is set.

### v1.2 stage A (2026-10-28)

- End the contest now during the freeze keeps the board frozen (V3-18). The remaining freeze is rounded up to whole minutes and never to zero, so the frozen moment moves at most 59 s earlier; before, an end inside the first minute of the freeze stored no freeze and released a held board at once. The confirm names the moment the board stays frozen at.
- The gap between submissions is per problem (V3-17). A student who submits A can submit B at once; before, B was refused for the rest of A's 30 s.
- Security: a flood of forged session cookies from one address no longer locks out real students behind the same address, such as a campus NAT (V3-19, security audit 2026-10-28 H1). A session the server issued or accepted in the last minute skips the per-address refusal and is checked against the database as before.
- A database from before v1.2 makes the server stop with "this database predates v3" (v3 is the old name of v1.2) and what to do (move it away or restore a v1.2 backup), instead of saying it was written by a newer release (walk bug B7).
- Grading correctness (stage A5, closing S1-08): a problem revision, its tags, samples or generator arguments that cannot be read are an error, never an empty list, so a pin update can no longer store no points and the AI-draft guard no longer fails open. The schema checks `json_valid` on revision samples and subtasks, problem tags and samples, subtask generator arguments and contest audit details, and revision tests are only examples or hidden. Four more `rows.Next` loops check `rows.Err`; the guard test now counts per loop and per variable. Tests prove a student's extra time keeps a contest live for the setter lane gate, the edit reason and both integrity retention passes.
- Tests pin the student workspace before stage B changes it: switching problems keeps each problem's code, an autosaved draft comes back from the server after a reload, running on your own input, the verdict's subtask rows, announcements and Dismiss. Browser tests find the editor and the toasts by role and name; the toast stack is a group named Notifications. Go tests cover End now with a personal extension and an excluded student missing from the board and the CSV.
- CI: every action is pinned to a commit SHA, CI runs on push only, the core path runs first in the browser job, the Playwright browser is cached, `make test` never reuses cached Go results, and Vitest reuses its workers (24 s to 4 s locally).
- README: the status line describes v1.2, the deploy steps no longer mention the removed deploy guard or the `age` key, and the load test guide says to copy `tools/dev-stack.sh` to the VM, since the release does not ship it.

### v1.2 stage 1 (2026-10-26)

- Integrity (V3-2, owner answer B): an organiser records one decision per student, No action, Warning or Exclude from this contest, with a reason; an excluded student leaves the board and the export. Appeals, proposals, the two-person rule, deadlines, notes, the rating and standing, notices, student progress, summaries, the class view, record views and the term rollover are removed. New: a CSV export of similar pairs. Retention keeps only sessions, integrity events, run payloads and backups (`05a31e1`).
- Removed per-contest co-organisers and student TAs: every organiser route needs the admin or owner role, and students get 403 on organiser routes before any contest is read (`4132775`).
- A published contest keeps its slug, so old links never need a redirect. Pinning a problem revision stays ("Update students now"); revision lists, statement diffs, the pin history and the served log are removed, and students learn of a change from the announcement (`06fbed7`).
- Every page is `noindex` and `robots.txt` disallows all: the server-filled page head, Open Graph, JSON-LD, the sitemap, `routes.json` and the web manifest are removed (`d4e4e2b`).
- Removed the contact form and its inbox (`/api/contact`); the footer email is the contact channel. Removed the deploy guard, `upgrade --force` and the site-updated banner; the no-deploy-within-48-hours rule is in the runbook (`52c913a`).
- Security: opening Podium without a session removes every draft left in the browser, so a lab PC does not keep the last student's code. Caddy sends HSTS. The server unit drops capabilities, devices and kernel access. A college domain that has signed in through Google Workspace once refuses Google accounts without the matching `hd` claim. Unknown session cookies count against a per-address budget before the database is read; the pre-auth burst falls from 5000 to 2500. CI checks out without a stored token, runs `go test -race`, and npm never runs install scripts.
- Removed the toolchain registry (V3-4): the server no longer stores the judge's compiler report, the console no longer flags toolchain drift, and the feed and export no longer carry `toolchain`. The judge protocol is unchanged.
- Backups are Litestream plus the nightly copy on the VM (V3-10). Removed the age-encrypted B2 copy, the rsync copy and the weekly automatic restore proof; `podium-check restore-proof` stays, run by hand once a term.
- Removed "Can a model solve this?" from the problem editor and `POST /api/admin/problems/{id}/solve` (V3-4). The AI wizard keeps drafting problems with all three providers.
- Themes: light, dark, high contrast light and high contrast dark, plus System (V3-8). A saved choice of a removed theme falls back to System.
- Two test kinds: examples and hidden tests (V3-5). Open tests are gone; a format 2 pack's open tests import as samples, exports write format 1, the shipped average-speed pack lists test 7 as a sample. The judge protocol is unchanged. The run headline reads "All 3 examples passed" or "2 of 3 examples failed" (S1-09).
- Every contest counts (V3-6): the `graded` setting, `confirm_ungraded` and live ungraded contests are gone; student times round to 100 ms in every contest. Practice after the end no longer reveals a hidden test while another contest that pins the same problem has not closed, drafts and upcoming ones included (security finding M2).
- One migration, `0001_v3.sql`, replaces v1.1's 0001 to 0015 (V3-3): 30 tables, down from 54, with `json_valid` checks on scoring JSON and the `contest_final` view. Not an upgrade: install fresh.
- Grading correctness (S1-08): every "over for everyone" query reads the `contest_final` view; the board refuses a score it cannot read instead of scoring zero; every `rows.Next` loop checks `rows.Err`; each organiser action writes its audit row in its own transaction, so a failed row rolls the change back; the organiser contest list no longer runs three queries per contest.

Nothing below is tagged or deployed. The v1.1 phases were once planned as their own releases (an old numbering that ran from `v1.0.0` to `v2.0.0`, now dropped); they reached `main` together. Any `v1.x.0` number in the entries below belongs to that dropped numbering. D236 is settled (V4-27, 2026-11-04): everything here ships inside the first release, `v2.0.0` Billota, installed fresh, with `UPGRADES_FROM` set to `v2.0.0`. The phase labels below say where each change came from.

### v1.1 P6 (close)

#### Backend (2026-10-21)

- No contract migration: P4's migrations 0013 and 0014 kept no column for a release, so the schema stays at 0014 (D259).
- `tools/install-test.sh` checks the upgrade-path refusals: an older release than `upgrades_from`, an unversioned install and a downgrade are refused before anything changes. A release must be named `vX.Y.Z` (`make release VERSION=vX.Y.Z` on an untagged commit), so every install can be upgraded later.
- Final security and code review of the whole v1.1 diff: `podium-check` no longer evaluates the server's `/healthz` numbers as shell code as root; `install.sh` makes podium's folders as podium, so a planted symlink cannot make root chown another folder; a rollback refuses to run on a missing or unreadable database; the configuration check runs before the deploy guard, so a forced deploy is recorded only for an upgrade that goes on; temporary files and the deploy folder on the VM get random names; `podium-server migrate` refuses a database in use; a failed prune no longer stops the copy off the VM; `check-secrets` knows age, PGP and fine-grained GitHub keys, alert URLs and key and database file names.
- The nightly check no longer fails on the pins retention releases, which would have refused every backup from the first contest's fourth anniversary; an expired contest is never summarised again as all zeros.
- A case shared during a student's live contest stays hidden until it ends, even when cleared first. A reviewer never sees signals, notes or rating lines of a case they are a student of. A co-organiser whose site role is student no longer reads extension reasons or the held reveal's full board. A renamed contest's old web path redirects only when signed in.
- Proposals, pin updates, the rating rollover and the results notice re-check what they read inside their write; the class view's most failed test ignores skipped tests; the feed shows no note count on a reviewer's own submissions; the term rollover label refuses tabs and hidden characters; new `extension` rows in the contest audit name the student by id only, without the email.

#### Frontend (2026-10-21)

- A student's first load no longer carries the organiser screens: every admin route loads on first visit. The entry script and its preloads fell from 675 kB to 332 kB (211 kB to 112 kB gzipped); a CI step fails when they pass 120 kB gzipped or the stylesheets 16 kB (F8.1, F8.3; the step has not run on GitHub yet).
- KaTeX and its stylesheet load only when a text holds maths; until then a formula reads as its TeX source. Statement images load lazily. The 500 face and Fragment Mono are preloaded with 400 and 600 (F8.2, D91).
- Toasts fade out at the short duration; the subtask strip fills by transform; both stay still under reduced motion. "Grade as the AI wrote it" names what is graded (F8.4).
- The problem editor's preview and context column sit under the sticky bar at any height, and fields reached from the error list clear it (F8.5, R3).
- Compile-error jump buttons start their name with the location they show (X6).
- Admin and reviewer forms mark required fields, say which are optional, and move focus to a field error the server returns (X7).
- Final web audit: date and time inputs show a focus ring on their calendar button, disclosure summaries are 24 px tall, and code, test data and compiler output are never machine-translated.

### Real-stack walkthrough fixes (2026-10-21)

Found by walking the whole organiser and student path on the real server, judge and web app (testing mode, side ports), not on mocks.

- Ending a contest early no longer moves the board's frozen moment into the past: results students had seen on the live board vanished behind "pending" when the freeze was counted back from the new end. Ending before the freeze drops it; ending during it keeps the frozen moment. The confirm says which.
- A student's open workspace reads the contest again when its event stream comes back after a server restart, and on every fallback poll: announcements, public answers, statement updates and time changes sent while it was down used to be lost until a reload.
- The console's student pickers (extra time, feed filter) name students by email beside the name; accounts without a name read "Student 3". The organisers' board carries each student's email for site admins only.
- After editing a problem a live contest pins, the editor links each contest's console, the console's attention strip names the problem with a newer revision until the contest closes, and a link's `#section` scrolls once the screen has drawn it.
- A question's page shows the 7-day reply deadline its first open starts, not the 21-day cap from before it.
- Students read back the appeal they sent; a reviewer who took part is told an owner adds an uninvolved one on People; proposing "Zero for one problem" preselects the problem the evidence is on.
- Tests without outputs or a subtask are named in one line ("Tests 1-6 have no expected output") in the editor and the server's list; a validated problem's advice is headed "Worth adding"; revision 1 reads "First recorded version"; a hidden test's withheld memory is blank instead of "0 KB"; People shows "No name" for an organiser who signed in without one; the class view's screen-reader words say "1 student".
- `tools/dev-stack.sh` passes `PODIUM_BASE_URL`, Vite reads `PODIUM_DEV_API` and the live Playwright config `PODIUM_LIVE_PORT`, so a second stack runs on side ports (`docs/OPERATIONS.md`).
- `web/tests-live/history.spec.ts` (C2-055): a mid-contest statement edit with its reason, "Update contest to revision N" and the student's banner and diff, against the real server.

### Walkthrough follow-ups (2026-10-21)

The "still awkward" items of the real-stack walk that needed no owner decision.

- A proposal waiting for a second reviewer shows where they look: the contest's case list carries each viewer's `may_confirm` and marks such cases "Waiting for your confirmation" with a count above the table, and the console's attention strip links "1 case waiting for your confirmation" to it, from a new count route that names nobody (`GET /api/admin/contests/{id}/integrity/waiting`). The notices are student-only, so no organiser notice (D321).
- A run time the server rounded to 0 reads "under 50 ms" in a graded contest and "under 5 ms" elsewhere, not "0 ms"; submissions and runs carry `time_step_ms` (D322).
- The workspace's limits line gives the time the selected language gets, with the reason ("Time limit 2 s in Java 21 (twice the problem's 1 s, as it runs slower than C++)"); each language carries the judge's `time_factor`. The validation report says "of the 2000 ms Java 21 gets (twice the problem's 1000 ms)"; the summary carries `reference_language` and `time_factor` (D323).
- The student home features a live or upcoming contest, or the newest past one the student took part in, never a contest they missed (D324).
- The judge waits for an isolate box another process is using (five tries over about 4 s) instead of failing the submission at once, then fails it with a judge error that names the likely cause; it never re-initialises a box it already holds (D325).
- The live Playwright specs follow the current screens: the "Problem bank" nav, adding problems that save at once, "Publish contest" with its confirm, the proposal-based case page and "Send explanation"; m4 ends its contest afterwards (D326).

### Tidy-up (2026-10-21)

- Closing the keyboard shortcuts list returns focus to the page heading when the element that opened it was replaced while it was open (for example "?" pressed while a problem loads); focus no longer falls to the page body.
- Inline code in statements and Markdown uses the mono optical size token; small spacing and rail-width values now come from tokens (design drift found by re-deriving the design document).
- Tests: the M3 memory-limit cases run with a 4 s time limit, as node22's took up to 2.5 s under load and was judged TLE (C2-011); pixel tests allow 20 pixels at threshold 0.1 and load every font face first (C2-046); two tests that failed only under parallel load wait for the state they need.

### Council run 2 fixes (2026-10-21)

#### Backend and operations

- `tools/deploy.sh` names the release before it asks the guard or builds: the commit's `vX.Y.Z` tag, or `VERSION=vX.Y.Z` for a drill build; anything else, or uncommitted changes, stops at once instead of after the build. `tools/deploy-test.sh` covers it in `make check`.
- `make package` builds the release tarball without `make check`, for the upgrade drill's build with a never-committed migration.
- The release workflow builds a tag only when `ci` passed on its commit, and `make release` refuses a `v1.5.0` or later release that still upgrades from the placeholder `v1.0.0`.
- A semester rollover apply can name its preview's time (`as_of`), so it disables only the accounts the preview listed.
- The organiser feed and the JSON export name the compilers that judged each submission (`toolchain`).
- `GET /api/events` accepts a browser's `?device=` id, so two phones of one model on one account count as two devices.
- A problem opened before its contest starts says the contest has not started yet, instead of asking to accept rules that cannot be accepted until the start.
- A reviewer who is a student of a case with a classmate can no longer write notes on the classmate's submissions in that contest, open a case from them (which copied the notes), read a manual case about them, see their note counts in the feed, or edit, confirm or decline their rating (D262 on every path). Notes and cases on one's own submission answer 404 instead of 400.
- Opening a case (from signals or from a submission) is logged as a read of it, as every later read is (D97).
- The bank's "hidden tests shown in practice" mark counts only published contests, and a problem whose hidden tests a published contest has shown can no longer be taken out of that contest, which used to make the mark disappear.
- `install.sh` reads the backup folder from `PODIUM_BACKUP_DIR` (upgrade, rollback record and verify), and nightly backups are named to the second.
- The rsync and encrypted copies never stop the local backup: a problem with their settings warns before it and fails the unit after it; `install.sh verify` checks the rsync copy's root key.

#### Frontend

- The problem editor knows open tests: an "Open tests (optional)" field under the samples, an "Open test" group instead of a red "in no subtask", and a judged change when they change. The AI drafts and the average-speed pack open clean.
- An unpublished contest past its start is a draft, not live: it says students cannot see it until it is published. Turning grading back on after an ungraded start asks first, and a problem the server keeps in its contest says why.
- The rules say that Run also checks open tests, and that an ungraded contest shows the first failing hidden test; the workspace names its open tests; the editor's grading and practice options say what they reveal.
- A refused problem shows the server's reason, with a link to the contest page when the rules are not accepted yet or the time is up.
- "Write to the organisers" is gone from the contest workspace and for organisers, and the contact page sends live contest questions to Messages; the organiser inbox is "Inbox" everywhere.
- A first-time organiser sees the steps to a first contest with what is done, a draft as the next contest says to publish it, and the empty Students list says how students arrive.
- A reviewer who loses a race on an integrity case sees the case as it now is; account actions on People wait until the account is named; the student record and the Students filter show the latest answer; the rollover applies as of its preview; the console names the compiler that judged each submission; the event stream carries the browser's device id.
- The problem editor's context column scrolls, so a long preview's last buttons can be reached; lazy organiser screens show a loading line and a reload button.
- Copy: "Choose a contest", "Send explanation", "Only organisers can ...", examples as help text instead of placeholders, "Problem revisions", the slug's help in the editor.
- Tests: the every-button test can fail (and covers organiser screens), toast checks look inside the toast region, fixed waits became signals, the mocks answer what Go answers, and the size budget counts the preloaded fonts (99.97 kB of 108).

### Council run 1 fixes (2026-10-21)

- Rollback keeps the database group-writable for Litestream; an upgrade that stopped half-way is refused instead of overwriting the release kept for rollback; a rollback says which forget-user erasures it undoes and writes them down to apply again; old pre-rollback database folders age out with the backups.
- The rsync copy off the VM runs as root with a root-only key; `podium-check` alerts on a stalled judge, and the judge stops (exit 4) after five refused tokens in a row.
- Student summaries are rebuilt after a rejudge during a build, a review decision or a settings change; a requeued job gets a fresh deadline; a submit, run or rejudge whose pinned revision moved after the Ready check is refused; migration 0014 lets students of a contest still live at the 0013 upgrade get their "results are final" notice.
- The bank marks problems whose hidden tests practice or an ungraded contest showed, and turning grading off after the start needs a confirm.
- A phone that changes network no longer counts as a second session. The appeals list is paged and logs its reads in one commit; the students pages read the summary columns in SQL; the notes dialog shows the program.
- Error toasts are never evicted by newer info toasts; a failed inbox delete shows inside its dialog; focus rings in the workspace are drawn; the contest page after the end keeps the answers for everyone; the Submit countdown keeps text contrast; the workspace toolbar is one row from 1100 px; the student link row stays out of the phone workspace; every event stream stops at sign-out.
- The no-JavaScript privacy page has its retention table, and `/contact` names the address to write to.

### v1.1 P5

#### Frontend: workspace (2026-10-21)

Student-facing: it goes live in a slot the deploy guard allows, announced in that contest's description. Each item is its own commit.

- Under 1024 px one strip sticks to the top: the time, the previous and next problem, the Problem, Code and Result tabs and Submit, which is always one tap away. The limits open the Problem tab (F7.2, audit S7).
- The workspace fills the window with no minimum height; short laptops (1366 by 768 at 125 percent) get a tighter title row, a narrower rail and a one-row toolbar (F7.3).
- When Submit or Run switches the tab by itself, focus moves to the result; when the time runs out, to the page title. On touch screens the editor and custom input are at least 16 px, and the on-screen keyboard resizes the page (F7.4).
- The result panel can be resized with a drag or the keyboard and hidden to one line that keeps the verdict; the size is kept on the device (F7.5). The verdict and subtask strip stay at the top of the result while the tests scroll (S5).
- Sign out during a live contest asks first; the draft is saved before the session ends (F7.6).
- The editor's keyboard hint is linked to the editor for screen readers; the page leaves room for the sticky strip when something takes focus (F7.7).
- Each editor language loads when it is chosen: 34 percent less editor code for C++ (F7.8).
- Rail titles take two lines; the rail is wider from 1280 px and the back link sits under the clock (F7.9, S6).
- "Reset to starter" in Editor settings asks first and saves at once, so a reload keeps the starter (F7.12).
- A practice submission shows its first failing hidden test in full, and every run its first failing sample or open test, with "Run on this input"; a contest submission never does. Runs count open tests in their headline (F7.13, D115).

### v1.1 P4

#### Backend (2026-10-20)

Schema change (0013, expand only; 0014 corrects one of its back-fills): rolling back across it is a restore. The privacy page waits for the owner's re-approval (input 29).

- Manual review: private notes on a contest submission for reviewers (deleted after 30 days unless a case is opened), and cases opened from a submission with its notes as evidence.
- Outcomes (warning, zero for a problem, referral) are proposed by one reviewer and confirmed by a second who did not open the case; the owner alone only as the sole organiser, with a reason. Zero for a problem changes the final board for every later computation, and the results page and organiser exports say so (D77 amended).
- Appeals within 14 days, ruled on by a reviewer who took no part; an upheld appeal removes the outcome, its rating change and its zero.
- Time limits: 7 days to reply from first opening, 21 at most, a reminder on day 5, 14 days to decide, appeal and rule, with overdue marks for the owner.
- Notices (case shared, reminder, decided, appeal ruled, standing adjusted, results final) in an inbox with an unread count on `GET /api/me`; never delivered during the student's live contest; no names, code or test data.
- The rating (0 to 10, organisers only) and the Standing band students see (D110): outcomes, manual edits with a reason (a band-lowering one needs a second organiser), appeals, and `podium-server semester-rollover LABEL`.
- The record page, the record view log and reviewer oversight for the owner (D97); the students table with its two filters, the student page with the class median, and the class view of a final contest.
- Per-student contest summaries written at final and after a rejudge; `GET /api/me/progress` and the organisers' progress route (C8); `hide_progress` in the preferences.
- Retention rows for notes, notices, record views, the rating history, summaries and standing entries; erasure also removes notices and summaries.
- The contest audit's `extension` rows record `reason_given` instead of the reason text.

#### Frontend: organiser screens (2026-10-21)

Organiser screens only, plus one line on the student standings and result; needs the P4 backend routes (C8, C9, C12) and the new `GET /api/admin/accounts`.

- Students at `/admin/students`, a new item in the organiser nav: every student sorted by name, never by score, with graded contests, the latest graded percent, the last submission and the rating; sort by rating on request; filters "Missed the last 2 graded contests" and "10 or more submissions, nothing accepted", each naming the contests it used; rows stack on phones.
- A student's page at `/admin/students/{id}`: score over time beside the class median (with "Show as table") and each contest's score, median, place, problems solved and accepted submissions; links to the record and to the progress page as the student sees it.
- The record page at `/admin/students/{id}/record` (every visit logged for the owner): the rating out of 10 and its band, its history with the line that crossed a band marked, "Edit rating" with a required reason and a confirmation naming the old and new band, "Waiting for a second organiser" when the band would drop, the standing as the student sees it, cases, private notes and appeals; an appeal against an adjustment is ruled on here.
- Cases are decided by proposal: "Take action" is replaced by "Propose an outcome" (warning, zero for one problem or referral, with the reason the student reads), a second reviewer who did not open the case confirms it, and the page shows the deadlines, "Overdue", the policy line and the two-person rule as it applies to you. Appeals on an outcome are ruled on the case page by a reviewer who took no part. The case list marks overdue cases and proposals waiting for a second reviewer.
- Private notes and "Open a case" from a submission, from the console feed; feed names, board names and result names open the student's progress page.
- Results: the class view (per problem and subtask, totals only), the line "Board updated on <date> after a review decision" (also on the student standings and result; the board carries no mark), the reveal, downloads and integrity beside the board. The exports' "zero by decision" column is explained beside the downloads.
- People: Account help looks any account up by email, students included, and disables its actions for an address with no account; new sections for the organisation details shown on public pages, the semester rollover (preview, then archive and disable), and, for the owner, integrity reviewers and the record view log; a jump list from 1280 px.
- The console's Changes say whether extra time came with a reason (`reason_given`), and list review decisions that changed the board.
- Shared: a danger secondary button style, split columns that never widen a phone page, MonoDigits keeps its spaces inside a badge, one `errorText` helper for failed requests on organiser screens, and focus reaches the heading of a lazily loaded screen.
- Backend: `GET /api/admin/accounts?email=` for owners and admins.

#### Frontend: student screens (2026-10-21)

The privacy text changed and waits for the owner's re-approval (input 29); it stays unlinked until then.

- "Your progress" at `/progress`, a new item in the student nav: the figures row, score over time (inline SVG with "Show as table"), each contest's problems drawn like standings cells, topics weakest first, difficulty, where points were lost with one line of guidance, and what to practise next. Only final results; the place is small and muted, and there is no comparison with anyone (D94, D95). Owners and admins open the same page at `/admin/users/{id}/progress`.
- Your contests sums up the final results in one line with a link to progress (D92). A final result links to progress and names the problem to practise next; nothing is asked while a board is frozen or held.
- Notices at `/notices`, with the unread count beside the account button and in the account menu: what happened, what to do, by when, and on a question the line "Nothing affects your marks until a person decides". Notices wait while the student is in a contest.
- `/integrity` is now "Questions and standing": the standing band and its dated lines with reasons, never a number, with an appeal for each line, then the questions. Each question has its own page, `/integrity/cases/{case}`, with the evidence (a manual case's lines highlighted), the explanation, the decision with its reason and the appeal form.
- "Hide my progress" in the account menu. A problem a review decision set to zero says so on the student's own result, with a link to the case.
- The privacy notice lists the P4 data: contest summaries, notices, private notes, questions, decisions and appeals, the standing, the organisers' rating, the record view log and the hide-progress choice, with who sees each.

### v1.1 P3

#### Backend (2026-10-20)

Schema change (0012); the head, manifest and robots work is live-safe on its own.

- Retention (D85, PLAN section 9): every period is one constant in `server/internal/retention/periods.go`, returned by `GET /api/auth/config` for the privacy page and listed in `docs/OPERATIONS.md`. A daily job empties run payloads after 30 days, deletes contact messages after 180 days, unused problem revisions after 90 days, and submissions and audit rows 4 years after the contest, keeping each expired contest's final standings in `contest_results`.
- `podium-server forget-user EMAIL` erases one person on request (dry run unless `-apply`): sessions, drafts, integrity events and contact messages go, the name and email become "Removed user N", scores stay.
- Semester rollover (`POST /api/admin/rollover`, owners): archives the term's contests and disables student accounts unseen for 180 days, after a preview.
- Public pages (D100): the server reads the web build's route manifest, answers unknown paths with status 404, fills the head of public pages (title, description, canonical, Open Graph, Twitter card, `index`) and keeps every other page `noindex` with `X-Robots-Tag`. `/privacy` reads without JavaScript once the build carries the approved text. New `robots.txt`, `sitemap.xml`, and an Organization JSON-LD on `/signin` from the site settings.
- Site settings (`PUT /api/admin/site-settings`, owners): organisation name, contact email, phone and privacy contact, returned by `GET /api/auth/config` as `organisation` (C5). The contact email replaces the owner's own address on public pages once entered. No contest data before sign-in.
- Contact form (C6): `POST /api/contact` for signed-in people, 5 per person and 100 in total per 24 hours, and an inbox for owners and admins (`GET` and `DELETE /api/admin/contact`). No mail is sent.
- Queue health on the organiser contest response (C10): waiting and judging jobs, the oldest wait, judge errors, unanswered clarifications and when a judge last asked for work.
- Before sign-in, requests are limited per client address with budgets sized for a class behind one NAT, a refused sign-in lands on `/signin?error=rate_limited`, and each Google sign-in attempt can finish only once (P0 security review, finding 4).
- `contest_problems.pinned_hash` is gone (the contract step for v1.2.0); `pinned_hash` on the contest response is now the pinned revision's hash. A v1.2.0 binary cannot read the new schema, so rolling back is a restore (`install.sh rollback` offers it).

#### Frontend: organiser (2026-10-21)

Ships with `v1.3.0`. Live-safe: organiser screens only; no student screen changes. Needs the C10 queue health fields of the P3 backend for the console's attention strip (older servers show fewer items).

- Problem editor (F5.1, F5.2, A3 to A6; audit O2): the 2,626-line route is split into section components under `components/problem/` (the route is under 700 lines). From 1280 px a sticky column beside the form holds the readiness panel and the preview. The panel names what blocks validation, the warnings, statement images without a description, the generate chain while it runs, and whether the validation covers this version or which unsaved judged changes need a new one; once validated it offers Add to a contest. A finished validation says its result in the sticky bar with a link that focuses the report. Sections follow their dependencies (statement, solutions, tests, generator, judging), the jump links carry a state and scroll as one row on phones, the checker reads in plain words with help, an unused generator is one line, removing the brute force, validator or generator can be undone until the next save, and the preview shows the samples as students see them.
- Problem bank (audit O6): import takes several packs at once and validates each in place; status is a badge; rows that are not validated offer Validate.
- Contest editor (F6.3; audit O1, O8): Publish contest is in the title row with a status line and a confirmation that lists the checks; a sticky checklist says what is missing; problems save on every add, remove and reorder (no Save problems) and show their points and pinned revision; Basics come first with Starts and Ends on one row; rules and scoring fold under a summary; holding the board for a reveal needs a freeze; leaving with unsaved settings asks first. Unpublished contests read Draft, and ended ones with practice read Ended, practice open, on every organiser screen.
- Contest list (F6.5; audit O6, O9): the state column is the organiser state badge, rows stack below 1024 px, row links are quiet buttons, and an empty list points to the problem bank.
- Console (F6.1, F6.2; audit O3, O5): an attention strip with time, freeze, judging, queue health, judge errors, the judge's last request for work, unanswered questions and toolchain drift; questions and announcements beside the feed; outcomes as students read them (Partial, 40 of 100); minutes from the start; a quiet Judge again per row; risky actions that state their effect; an announcement preview and confirmation; one list of standard answers; a failed refresh that keeps the rows; End the contest now.
- Reveal (F6.4): room-scale rows, the action colour only on the row that just moved, Skip to the top 10, Release the full board at the end, a board that was never frozen says there is nothing to reveal, plain labels, and a FLIP loop that reads before it writes.
- AI (audit O7, A7): the key form is shown inline in the wizard when no key or model is active; the wizard follows the draft until it is validated; two copy defects fixed; Generate draft.
- People (audit O10): Account help says whose account it acts on when the page knows it, each confirmation names the person, Disable account is a danger-coloured secondary button, and Getting started counts organisers other than the configured owner.
- Integrity (F6.2, C3, C7): checking again asks first; Open a case comes after the timelines. (The Take action button described here was replaced in P4 by propose and confirm; council C1-003.)
- Dates on organiser screens set only their digits in mono (audit O9).

#### Frontend: student and styles (2026-10-21)

The workspace items (S2, S4) are student-facing; each is its own commit.

- A shared layout and control system (usability audit 2026-10-20): a two-column working layout from 1280 px with a sticky context column (`.page-split`), surface panels for task areas, badges for state and verdict words, one button system (32 px, one primary per view, quiet row and bar actions with no underline) and mono only for digits (`MonoDigits`). The editor well has a visible edge in dark themes.
- Messages that arrived while a student was away (a reload, coming back from the contest page) now show in the banner and as the count on Messages, until read on that device (S1).
- The Console count of unanswered questions shows on every organiser contest screen again (O4: the request missed the API).
- Before the start the countdown is the display figure, then the honour code with the start button; the rules and the workspace guide sit beside it (S3).
- After the end the place is the display figure, one line names the end and the score, the newest submission opens by itself, and the answers to the student's own questions are on the page (S9).
- Your contests pins the live or next contest on top with its countdown and one button (S10).
- Standings cells draw the earned share as a bar along the bottom, a tried zero reads as a zero, the legend is one line with a disclosure, and Jump to you steps aside while the own row is in view (S8).
- The workspace toolbar is one row; font size and Tab moves focus moved into Editor settings; Custom input opens in the result pane; the workspace fills the window under the header (S2). The submit gap counts down inside the button, and a submit after a run that did not compile asks once (S4).
- Sign-in and the footer show the organisation's name, email and phone (C5); `/signin?error=rate_limited` explains itself; signed-in people can write to the organisers at `/contact`, and owners and admins read the messages at `/admin/contact` (C6).
- The privacy notice is drafted and built for the no-JavaScript page; it stays unlinked and non-public until the owner approves it (D85).
- A social card, `favicon.ico`, a touch icon and a web manifest; a Playwright crawl of every link and button.
- "The site was updated at 14:02" for students after an emergency deploy, once per update (D112).

### v1.1 P2

#### Backend (2026-10-20)

Schema change (0010, 0011). Judge protocol 3: install on the server and the judge together.

- Problem revisions (D61): every save that changes a problem makes a numbered, immutable revision with its statement, limits, solutions by hash and tests by kind; saves that change nothing make none. Revision 1 is back-filled for every problem; a contest pin older than its problem becomes a "reconstructed" revision (tests only). While a live contest pins a problem, a change needs a reason.
- Contests pin a revision. Students are served the pinned revision's statement and samples, never the bank's working copy. "Update contest to revision N" (`PUT /api/admin/contests/{id}/problems/{label}/revision`) moves the pin with a prefilled announcement; the pin history is on the contest response; submissions, runs and rejudges record the revision they were judged against.
- The served log records the first time each student is served each revision; `podium-server saw` answers "what did X see at T".
- Students read the statement history of a contest problem with a line diff (`GET /api/contests/{slug}/problems/{label}/revisions`), statements only; a `statement` event and `statement_updated_at` drive the "Statement updated" banner. Organisers read revisions and diffs on the problem routes.
- Site audit (D62): role, domain, account, session, Google link, run mode and forced deploy changes, with the actor as they were, on `GET /api/admin/site-audit` (People, History). Contest roster entries in the audit name the emails added and removed; the contest audit takes `action` and `actor` filters (console, Changes). A test proves no AI key, session token, cookie or OAuth code reaches either table.
- Renamed contests: the old slug answers `301` on the web app's and the API's GET paths, and cannot be given to another contest.
- Open tests (D115), pack format 2: a third kind of test beside samples and subtasks. Run checks them after the samples and stops at the first failure, which it reveals with its input, expected output and the program's output. A practice submission (and one in an ungraded contest) reveals its first failing hidden test; a counting submission never does. The AI wizard proposes open tests; the `average-speed` example has one.
- `GET /api/me` carries `site_updated_at` for 12 hours after a forced deploy (D112), and `deploy-check -force` writes a site audit row once the table exists.
- `podium-server migrate -db COPY` rehearses an upgrade on a copy; `check` reports any problem whose working copy skipped its revision; `runs-report` gives the P2 calibration row of runs with a custom input per contest.
- Append-only tables honour a retention cutoff row (D69), which the P3 retention job will write.

#### Frontend (2026-10-20)

The history screens need the backend's C3 and C4 routes.

- Organisers get their own navigation, named by job: Contests, Problem bank and People. Signing in lands them on their contest list, with the live or next contest first, its countdown, its unanswered questions and Console first in its links. Live and frozen contests stay at the top, also when extended.
- One account menu: who is signed in and as what, Theme and colours (now a dialog), Keyboard shortcuts and Sign out. The header fits one row from 768 px. Students on phones keep their links in the header with no Menu button. Signing out saves the code being written first.
- Each contest's organiser screens link to the contest as students see it and show the unanswered questions on the Console tab; the tabs wrap on narrow phones instead of scrolling the page.
- Every page's footer names the organisers' contact email. A page that does not exist says which address failed and offers the links that fit you. Organiser tab titles start with the page ("Console · Week 6 contest").
- People: rows stack on phones; after adding an organiser the page says what address to send them, with Copy; someone who has not signed in reads "Invited"; a role changes from its row after a confirmation; account repairs share one Account help form; a fresh install starts with a three-step checklist; and History lists every change to people, domains and the site.
- Your contests: an Open contest button on live rows, digits in mono and words in the text face ("240 of 300"), the length and problem count shown at every width, and a frozen contest reads Live with "standings frozen" in its countdown.
- Before a contest starts, the rules teach the two buttons ("Run on samples ... never counts", "Submit grades your code on hidden tests", "A later, worse submission never lowers your score"), "How the workspace works" shows an example result with the real verdict panel, a late arrival reads that their time is already running, and a screen reader hears when Start opens.
- Workspace: "Submitted, 3rd in queue"; pacing refusals ("Try again in 12 s") are a muted line beside Submit, never a red alert; "Your score on this problem stays 60 of 100" after a lower score; "3 of 15 submissions used"; partial scores fill the rail in the partial colour; the open problem has a border; the last five minutes are a sentence under the clock; Run and Submit have their icons; the key hint is left out on touch screens; "Submit again" and "Run again" after a failed send; Submit reads "Submitting" while it sends.
- The rail says not tried, tried or solved (not submitted or submitted in an exam), counts "2 of 5 tried" during the contest, and has a Rules link that opens the contest's rules and what is recorded. A failing sample offers "Run on this input", which puts its input in the custom input box and runs it.
- An answer an organiser gives everyone now reaches every student as a banner ("An organiser answered a question for everyone").
- Standings: the board is as wide as its content, the legend explains the shading, "+2" and the dash, long names wrap on phones, your place is the one large figure ("7 of 24"), and a screen reader hears when your place changes.
- Screen readers hear run results, compile errors, announcements and toasts through one always-present announcer.
- History: a statement updated during a contest says so with "See what changed" and a line diff; the problem editor lists its revisions and compares them, and asks why while a contest is running with it; the console updates a contest to a new revision with a prefilled announcement, says which revision a rejudge uses, and its audit log is now Changes with filters.
- The Nordic slate theme's action colour is a calmer blue.
- `/privacy` exists for the drafted notice; nothing links it until the owner approves the text (D85).

### v1.1 P1

#### Backend (2026-10-20)

- AI wizard with three providers (D111): Anthropic, OpenAI and Google Gemini. The key form lists each provider's current models from its own models endpoint, filtered to models that can write a problem, and takes a typed model id too; no model id is written in the server. One key per provider per session, still memory-only. New routes `GET /api/admin/ai/providers` and `GET /api/admin/ai/models`; each provider's refused key, used-up quota and unknown model say what to do in one sentence.
- The Anthropic client sends adaptive thinking explicitly and puts a cache breakpoint on its fixed system prompt; billing errors read as "no credit left".
- `podium-server -version` and `podium-judge -version`: version, commit, build date, schema and judge protocol. `/healthz` adds the version and schema for callers on the VM only.
- Release `MANIFEST` and `SHA256SUMS` in the tarball; `install.sh upgrade` checks the sums and refuses an installed release older than the new one's `upgrades_from`, and a downgrade. A tag push builds a draft GitHub release.
- Judge protocol version 2: a judge of another release is answered `426` and stops with "judge protocol 2 needed, this judge speaks 1: install the same release on both" instead of retrying.
- Toolchain registry (migration 0009): the judge reports its compilers, runtimes, isolate and kernel at start; every job records which toolchain ran it, and the contest console response flags pinned problems validated on another toolchain (`toolchain_drift`).
- `install.sh hold` and `unhold` for the compilers, runtimes and isolate. `problem.yaml` gains `format: 1`; a newer format is refused with the version named.
- `podium-judge selftest` runs the hostile-program suite on the host and prints PASS or FAIL per program; CI runs the suite on GitHub's ubuntu-24.04 runner.
- Litestream and the B2 upload run as a new `podium-backup` user, so a compromised server cannot read the bucket keys (D116). The judge cleans every lane's sandbox when it stops. The unused `Settings.ExtraBase` hook is gone.

#### Frontend (2026-10-20)

Live-safe: the token pass is one commit, so reverting it restores the v1.0 look.

- A calmer, more even look (Direction A with one display figure kept for standings, D80): small text is 14 px, every page title, section and subsection has one size on every screen, links have a thinner underline that fills on hover, buttons show hover and pressed states, table headers recede, rows you can open show a quiet hover, and mono digits sit one optical step smaller beside the text.
- Every screen has the same header: organiser screens show where you are as a breadcrumb trail ("Contest admin, Week 6 contest, Console"), student screens keep one back link.
- Loading, error, no access, not found and empty states read the same everywhere; a screen you cannot open names the organisers' contact email.
- Dialogs share one shell: a dimmer backdrop in dark themes too, the title and close button stay in view while the dialog scrolls, and on phones the dialog opens at the top so the keyboard never covers its fields.
- On phones, the contest lists, problem bank, console feed, integrity tables and the Results statistics stack as rows, and a whole row opens what it names. The Results statistics no longer scroll sideways at 320 px.
- Windows high-contrast mode keeps the selected tab, the current contest tab, the next reveal row, the subtask strip and the rail bars visible.
- AI assistant: choose Anthropic, OpenAI or Google Gemini and keep one key for each; the model picker shows the provider's own current list, and any model id can be typed. The wizard says which provider and model made a draft.
- Contrast fixes: comments stay readable on a selection in the code editor in every theme, control borders reach 3:1 in Overcast, OLED black and Nordic slate, and the error toast's Dismiss keeps its contrast on hover.
- For the server: the build writes `routes.json` (each route's title, description and whether it is public), and `index.html` has the `podium:head` and `podium:body` blocks the server will fill in P3.

### v1.1 P0

#### Backend (2026-10-20)

- `install.sh upgrade [--force "<reason>"]`: asks the deploy guard, checks that every variable the new release's examples name exists in `/etc/podium/*.env` (names only), drains the judge, takes a backup, keeps the running release in `/usr/local/lib/podium/previous/`, installs, starts the server and waits for `/healthz`, starts the judge, verifies, and prints the backup folder and the rollback command.
- `install.sh rollback`: puts the previous binaries back; when the upgrade applied a migration, restores the pre-upgrade backup after a typed confirmation that names what is lost.
- `install.sh verify`: units, `/healthz`, judge API 401, ufw, loopback listeners, production mode, env files root 600 with no placeholder (names only), alert webhook, backup folder mode, time sync. Exits 1 on any failure.
- `podium-server deploy-check`: the deploy guard (D112). Reads the published contests from the database, so it works with the server down; refuses in the 48 hours before a contest, while it runs, and while its queue drains. `-force` records the reason in each refusing contest's audit log (`deploy_forced`).
- `tools/deploy.sh HOST` and `make deploy HOST=...`: guard, `make release`, confirmation before anything leaves the machine, `scp`, `install.sh upgrade`.
- The judge stops gracefully: the first SIGTERM stops claiming and lets running jobs finish and report; the unit waits up to 20 minutes and signals only the worker.
- Encrypted copy off the VM: each nightly backup is packed, encrypted with `age` to the owner's public key and uploaded to B2 with `rclone`; a heartbeat URL is pinged after a good run. `podium-backup` prints every variable it reads as set, default or missing.
- Alerts with nothing resident: `podium-alert@.service` on the failure of the server, judge, Litestream, backup and checker units; `podium-check.timer` every 15 minutes for free space, WAL size, Litestream running and uploading, the encrypted copy's age, and a weekly restore of the bucket's newest database checked with `podium-server check -hash`. Posts to an ntfy topic.
- Fresh installs reach the end: `caddy` runs last and skips while `PODIUM_BASE_URL` is a placeholder or DNS does not point at the VM; isolate's tuning (transparent huge pages off, core pattern, hard-link protection) survives reboots.
- `make release` on a fresh clone installs `web/node_modules`; the placeholder check reads the app's source instead of vendor chunks.
- New variables (all optional, in `/etc/podium/backup.env` and `/etc/podium/alert.env`): `PODIUM_BACKUP_AGE_RECIPIENT`, `PODIUM_BACKUP_B2_PATH`, `RCLONE_CONFIG_B2_TYPE`, `RCLONE_CONFIG_B2_ACCOUNT`, `RCLONE_CONFIG_B2_KEY`, `PODIUM_HEARTBEAT_URL`, `PODIUM_ALERT_WEBHOOK`.
- amd64 only, stated in the README and OPERATIONS, and enforced by `install.sh`.

#### Frontend (2026-10-20)

- The console's "Waiting or judging" filter works, and a new "Judge error" filter lists submissions the judge could not finish: the feed's `verdict` parameter takes `pending` (queued or being judged) and `error` as states (B2).
- On phones the standings header stays on screen while the rows scroll (B3).
- The reveal enters full screen when it opens and leaves it on exit (B4); the row climbing to its new place is drawn above the rows it passes (B5).
- The AI wizard shows its second step as done when the wizard is done (B6).
- The console's audit log names a forced deploy (`deploy_forced`, written by `podium-server deploy-check -force`) with its release and reason.
- Unpublishing (or publishing) a live contest asks first, like any other change students see at once (B7).
- Test suite: an axe-core accessibility pass over every route at 1440 and 320 px with forced-colours screenshots (`web/tests/a11y.spec.ts`, new dev dependency `@axe-core/playwright` 4.13.0), the student workspace and contest screens at more sizes and with touch emulation, pixel comparisons of the student screens (`web/tests/baseline.spec.ts`, references kept outside git), more contrast pairs in the theme test, and the specs' mocks moved to `web/tests/mocks/`.
- Docs: the console feed's `verdict` values in `docs/API.md`; unmeasured judge capacity figures removed from `docs/RUNBOOK.md` until the VM is measured.

### Security council fixes (2026-10-18)

- Co-organisers whose site role is student can no longer change a contest's schedule or rules once it starts, replace the roster, give extra time, extend, pause, resume or rejudge. They see results only when students do (no exam-mode verdicts, the frozen board during the freeze, no stats or exports until then), including on their own submissions. Extensions go only to students on the roster or taking part.
- Testing mode refuses requests from anywhere but this machine's browser (any proxy header or a public `Host`), test sign-in needs the page's own `Origin`, and starting in another mode ends every session and demotes organisers no Google account vouches for.
- Sessions end when the browser closes and at most 12 hours after sign-in; Google sign-in accepts only a sign-in from the last 5 minutes, so a lab PC's previous Google session is not one click away. Owners can end someone's sessions and disable or re-enable accounts from the People page.
- New append-only contest audit log (migration 0008) for settings, problems, roster, extensions, extend, pause, resume, rejudges, the reveal, the editorial and co-organisers; shown in the console, included in the JSON export, `GET /api/admin/contests/{id}/audit`.
- Validation reports tests the brute force did not finish and fails with fewer than half cross-checked. The `ai draft` tag stays until a person changes the statement or a solution (which withdraws the validation). Graded contests take an AI problem only with a person-written solution or an admin's reason, recorded in the audit log. New setter checklist in `docs/AUTHORING.md`.
- A student whose program takes the whole compile time limit can no longer hold the judge's compile lock by pressing Run in a loop: the judge caches that compile error for 10 minutes, and the server refuses that student's Run and Submit for 60 seconds. Judge compile reports carry `timed_out`, accepted only on a CE.

### Milestone M7: hardening (2026-10-18)

- Load test in `tools/loadtest/`: a k6 script that plays a whole contest per student (testing-mode sign-in, an event stream held for the session, workspaces, drafts every 10 to 20 s, standings, integrity batches, runs and submissions with an end-of-contest spike, retries after 429), fixed and window start modes, per-route latency, 429 counts, event stream reconnects and the judge queue every 5 s; a seed script (imports and validates the example packs, creates the students) and a summary script (queue CSV, peak, throughput, drain time). Results: the M7 desktop numbers are in the next item; that note was not kept, and the VM rerun goes in `cache/v2-plan/drills/` (not shipped).
- SQLite writes now take turns in Go before they reach SQLite (`server/internal/db/writegate.go`), and the pool has 8 connections instead of 4. At 700 students the busy handler's sleep-and-poll hand-off between writers had filled every connection: API p95 586 ms, judging stalled for 90 s and every event stream was dropped once. With the gate, the same load gives p95 10.3 ms and no dropped streams. A write that waits 10 s fails with "database is busy", as before.
- `GET /api/admin/metrics` (owners and admins): queue depth and leased jobs by kind, the oldest waiting job, jobs closed in the last minute and five minutes, submission wait and verdict percentiles over ten minutes, failures, event streams, SQLite pool use and waits, server memory. Documented in `docs/OPERATIONS.md`, "Metrics", and `docs/API.md`.
- Backups: Litestream 0.5.16 (pinned, checksum-verified by `install.sh litestream`) streams the database to an S3-compatible bucket, Backblaze B2 by default, uploading every 10 s and keeping 14 days; credentials and bucket in `/etc/podium/litestream.env` (template `deploy/litestream.env.example`), checked at start-up by the unit. A nightly `podium-backup.timer` copies the database with SQLite's online backup and hard-links the test files into `/var/backups/podium/<date>`, checks the copy, and keeps 14 days.
- `podium-server check [-db F] [-tests D] [-hash]`: a read-only check of a database and its test files (integrity and foreign key checks, migrations against the binary, row counts, every recorded file present with its size or content). Used by the nightly backup and by `podium-restore` (`tools/restore.sh` in a checkout), which restores a nightly backup or the bucket (newest, or any moment in 14 days) into a scratch directory and checks it. Restore rehearsed against a local replica in M7 (that note was not kept); the drill onto a blank VM goes in `cache/v2-plan/drills/` (not shipped).
- The judge's blob cache is bounded: `PODIUM_JUDGE_BLOB_CACHE_MB` (new, optional, default 2048) caps `blobs/`; after each job the least recently used files no running job holds are removed down to 90 % of the cap. The compile cache keeps its 500 MB cap.
- The server removes test files and sources nothing refers to any more in its 12-hourly retention pass: not a test, not a submission's or run's source, not named by a job that is waiting, running or under a week old, and not saved in the last day. Saving a blob now refreshes its row and checks the file inside the same transaction, so a removal and a save cannot leave a row without its file.
- `docs/RUNBOOK.md`: contest-day checklists, what to watch in the metrics and when to act, pausing, extending, rejudging after a bad test, a dead judge, a server restart, locked-out students, restoring from a backup, and the dry run with real students with a template for the list of fixes.
- Security council items S3, S7 and S8 (the parts outside the identity and contest code): backups are created with umask 077 in a 700 folder, and `/etc/podium/backup.env` (optional, template `deploy/backup.env.example`) can copy each night's backup off the VM with rsync over ssh (`PODIUM_BACKUP_RSYNC`, `PODIUM_BACKUP_KEEP_DAYS`). The server unit sets `GOMEMLIMIT=220MiB` under its 300 MB cap. A request must arrive whole within 15 s (was 120 s); pack import, test replacement and roster upload extend their own deadline to 120 s. Each browser session may hold 8 open API requests at once (event streams aside), then `429`. Caddy refuses bodies over 33 MB and its admin API is off (`install.sh caddy` restarts Caddy instead of reloading). New `install.sh firewall` step: ufw with only ssh, 80 and 443 inbound, and a warning while ssh accepts passwords. Production refuses a `PODIUM_LISTEN` that is not loopback. `docs/OPERATIONS.md` documents how `X-Forwarded-For` is trusted and how to restrict a remote judge's tunnel key to port 8081.
- `tools/dev-stack.sh` takes `PODIUM_LISTEN`, `PODIUM_JUDGE_LISTEN`, `PODIUM_LOG_LEVEL` and `PODIUM_DEV_CPUS` (pins both services to some CPUs, to approximate the VM). `install.sh packages` adds `jq`.

### Milestone M6: design pass (2026-10-18)

- The web app was audited against the web interface guidelines, the accessibility rules and design.md, and fixed where it fell short.
- Live regions announce from every layout; focus moves somewhere sensible when the focused button disables itself or disappears (the reveal's Next, Back and Start over among them); errors that appear without a field take focus; the editor's focus ring is drawn in the keyword colour so it meets 3:1 on every editor well.
- Copy made consistent: "Standings" and "Problem bank" everywhere, plain words on student screens.
- Keyboard shortcuts: `?` opens a list of every shortcut from anywhere except while typing; `[` and `]` open the previous and next problem in a contest, also not while typing (both are common in code). A "Keyboard shortcuts" link in the footer.
- Keyboard-only run-throughs in Playwright: a student starts a contest, solves, submits, reads the verdict, asks a question and checks the standings; an organiser edits a contest, runs the console and walks the reveal (`web/tests/keyboard.ts`).

### Milestone M5: AI wizard (2026-10-18)

- AI wizard (server): "New problem with AI" writes a whole stdin/stdout problem from a brief (topic, difficulty, constraints, subtask ideas) or from pasted text of an existing problem (at most 20,000 characters, rewritten in the model's own words): statement, samples, subtasks, C++ reference, Python brute force, generator and validator, checker and limits. The answer becomes a draft with origin `ai` and the tag "ai draft", and input generation is queued at once, which chains output generation and validation.
- Bring your own key (decision D50): an admin pastes an Anthropic key per session; it is checked with a model lookup that costs no tokens and held in server memory only, for 2 hours, forgotten on sign-out and restart. It never reaches the database, logs, errors, job payloads or the judge; an end-to-end test searches the log output, the SQLite files and the blob store for it after a full run. No new environment variable.
- Anthropic client on the official Go SDK (`anthropic-sdk-go` v1.78.0): streamed requests, structured outputs with a JSON schema for the whole problem, effort `high`, Claude Opus 5.5 by default (Sonnet 5.5 and Haiku 5.5 on offer), server-side refusal fallbacks for Opus and Sonnet (D54). Answers are checked against the wizard's rules and the editor's field rules and retried once with the reasons; refusals, cut-off answers, rate limits and outages are reported in words. The pasted text travels as delimited data and is never treated as instructions.
- "Can a model solve this?": sends the statement alone and judges the model's C++ answer as the admin's own submission.
- Tests from a generator: problems gain a generator and a plan of tests (subtask, seed, arguments); packs gain `generator.py` and `tests.yaml`, and subtasks `generator_args`. New job kind `generate_inputs` (priority 85): the judge runs the generator in isolate once per planned test and uploads each input under the M3 upload rules; on success, outputs are generated and then the problem is validated. Failures name the test, subtask and seed. The generator is not part of the content hash; a plan hash in the job stops stale inputs (D53).
- No AI draft joins a contest until a person has saved it, even when the chain validated it.
- New routes: `GET`, `PUT` and `DELETE /api/admin/ai/key`, `POST /api/admin/ai/wizard`, `GET /api/admin/ai/wizard/{id}`, `POST /api/admin/problems/{id}/solve`, `POST /api/admin/problems/{id}/generate-inputs`, `GET /api/admin/problems/{id}/input-generation`; the problem JSON gains `generator`, `plan` and `subtasks[].generator_args`; new events `wizard` and `input_generation`. One AI request per admin at a time, 3 minutes each.
- Testing mode offers a fake provider with two canned problems, so the whole pipeline runs without a key or a network.
- Migration `0007_wizard.sql`: generator columns, `input_generations`, and `generate_inputs` added to the `jobs.kind` CHECK in place with SQLite's `writable_schema` procedure, since a table rebuild would cascade into `job_results` (D52). Take a backup before upgrading.

### Integrity checks (2026-10-18)

- Integrity checks after a contest (decisions D47 and D49), run by owners, admins and co-organisers who are not students, once the contest is over for everyone. Four signals: similar code (per-language lexers, winnowing, containment with the reference, brute force and class-wide idioms subtracted, programs under 40 tokens skipped, pairs at 0.6 or more and clusters), the same wrong output on hidden tests (across languages), hard-coded expected outputs, and probing. Strength in words with the raw number beside it; no AI-likelihood score and nothing automatic. Migration `0006_integrity.sql`.
- The check runs in one background goroutine on the server, not on the judge: nothing is executed, and the judge never holds every source. One check at a time per server; a check left running by a restart is marked failed at start-up.
- Organiser routes under `/api/admin/contests/{id}/integrity` (run, latest run with `users` and `problems` maps, side-by-side pair with matched spans, a student's timeline, cases) and `/api/admin/integrity/cases/{case}` (read, change state with a note). Refusals: `409 contest_live` before every window has closed, `409 busy` while a check runs. Ids from another contest are `404`.
- Review cases: opened from signals with a reason of at least 20 characters, evidence copied at opening so a re-run cannot change it, shared with the students before any action, cleared or actioned with a reason. Every change is an append-only decision, and opens and decisions are logged by id.
- Students: `GET /api/integrity/cases` lists cases shared with them, with only their own evidence and code (never another student's name or program, nor the reviewers' notes), and `PUT /api/integrity/cases/{case}/explanation` until the decision.
- Retention: the 180-day job skips students in an open or awaiting_student case for that contest; a closed case's evidence and explanations are emptied 2 years after its decision, and its decision log is kept.
- Review fixes: Hard-coded answers no longer flag fixed words and constants the problem names (IMPOSSIBLE, 1000000000) and run in one pass per distinct program. Probing ignores compile errors and honest step-by-step fixes. Similar-code strength now needs enough shared code, the common-code limit is counted per language, and the pages show how much code is behind a score. A case's compare view shows its own evidence, and signal ids are never reused. Decisions follow the students' turn: action waits until each student explained after the latest share or had 7 days, a reopen needs a new share, and a decision is refused if an explanation changed since the page loaded; every explanation version is kept. The decision log names reviewers and the database refuses to edit it. Checks and signals are deleted 180 days after the contest. Student co-organisers no longer receive classmates' typed, pasted and focus counts in the console feed. `#define` bodies and strings passed to Python `exec` or `eval` are compared as code. Migration 0006 was edited in place (unreleased): recreate development databases.

### Milestone M4: contests (2026-10-18)

- Contests (server): fixed start or a flexible window per student, freeze, best-per-subtask or best-submission scoring, domain or roster access, subtask or exam feedback, graded flag, practice after the end, per-contest gap between submits, submissions per problem and languages, honour code with recorded acceptance, editorial. Migration `0005_contests.sql`.
- Problems are pinned to the validated content hash when added; a problem edited since is refused for publishing, running, submitting and rejudging until it is validated and added again.
- Student routes under `/api/contests/`: the list (live, upcoming, past), the contest page, Start (accepts the honour code; starts the clock in window mode), the contest workspace (the M3 shapes plus label, window and why Run or Submit is off), standings and clarifications. Every answer carries `server_now`; every time rule uses the server's clock.
- Standings computed from submissions and cached in memory per contest and variant, recomputed after any finished submission, rejudge, pin change or extension. Frozen board with "+N" pending cells; students see it from the freeze until every window has closed (window mode and exam feedback: no board until their own window closes), with an optional hold until an organiser reveals. Names on the board come from the roster or the account, never an email.
- Organiser routes under `/api/admin/contests/`: create, edit, archive, clone, problems, roster (CSV or JSON), co-organisers, personal extensions, extend for everyone, pause and resume judging, live feed, rejudge (a problem or one submission, priority 50), announcements, clarifications (answer, make public), standings, reveal (frozen and full boards), CSV and JSON export (spreadsheet formulas neutralised), per-problem stats, editorial. Co-organisers manage only their contests; everyone else gets 404.
- Live contest events on `GET /api/events`: `standings` (version only, sent once the new board is ready, at most about every 2 s), `announcement`, `clarification` (to the asker unless public) and `contest` (new end time), sent to the contest's connected members.
- Judge queue: jobs of a paused contest wait at claim; while a graded contest is live, at most one validation or generation job is leased at a time.
- Integrity (D47): a second event stream from another browser during a live contest is recorded; a retention job deletes integrity events and clears per-submission integrity counts 180 days after a contest ended.
- Security review fixes (`m3-security-2`): students get the coarse, contest-aware view on every path (submission reads, the workspace list, a repeated client key, live events), times rounded to 100 ms in graded contests, exam mode hiding results everywhere, and per-test progress hidden inside unfinished subtasks; client keys are scoped per contest; run rows no longer store code or input inline and the run checks read only a covering index; drafts (one per 2 s) and integrity batches (one per 5 s) are rate limited and events are validated before the write lock; a replaced event stream gets a final `replaced` event; at least every other claim goes to a submission when runs are queued; a program that makes its own output unreadable gets empty output instead of failing the job; upload slots are reserved atomically; event streams close when their session ends.

- M4 security review fixes (`m4-security`): standings recompute once per contest and variant at a time, at most every 2 s, from an index-only read of a new per-submission `earned` column (300 students: 34 ms, was 0.87 s), with the last board served meanwhile and the event sent once the new board is ready; only owners and admins choose a contest's problems or publish it, and co-organisers get the student view and the contest's limits; exam mode never refuses or notifies in a way that depends on judging; rejudges replace submissions still waiting on old tests, never double up, and a replaced job cannot overwrite a result; the fixed-start freeze ignores personal extensions; judge failures show in exam mode and do not count toward the per-problem limit; editorial and practice wait for every window; boards score against the subtask points pinned with each problem; the clarification cap is atomic; heavy reads are rate limited per user and the contest list loads in two queries; judge uploads stream to disk and unused uploads are deleted.
- Contest page problems carry `my_submission_count`; replacing a roster answers with how many were added and removed.

### Milestone M3: submissions (2026-10-18)

- Student workspace: statement with copyable samples, CodeMirror 6 editor in C++, Java, Python and JavaScript, Run on samples or on a custom input, Submit, and a verdict panel with a subtask strip that fills as tests are judged, per-test rows, queue position and compile errors verbatim. Three columns from 1024 px, tabs below. Ctrl+Enter submits, Ctrl+' runs.
- Until contests arrive in M4, organisers reach it with "Try as a student" in the problem editor and "Try" in the bank (`/admin/problems/{id}/try`); the bank is never shown to students.
- Drafts saved to the server every 10 s and on blur, mirrored in the browser; a refresh restores the newer copy.
- New job kinds `run`, `submit` and `generate` on the M2 judge protocol, with priorities 10, 20 to 30 (a fair queue that puts a first attempt ahead of a tenth) and 85.
- Scoring on the server from per-test results: samples first, all-or-nothing subtasks, judging stops at a failing sample and at the first failure in a subtask (the rest `SK`), unreported tests `IE`, an empty subtask earns nothing. A job the judge cannot finish leaves the submission in `error`, not counted.
- Live updates over server-sent events (`GET /api/events`): `submission`, `run` and a `clock` event every 25 s; 4 streams per user, 5,000 in total, slow clients dropped; the page falls back to polling every 15 s. No Caddy change needed.
- Hidden tests stay hidden (decision D47): submit reports carrying output text, or checker messages on hidden tests, are refused; live events for students are coarse (no per-test memory on hidden tests, memory in 16 MB steps, rounded times) and sent per subtask.
- Rate limits: one pending submission per user per problem, 5 s between an organiser's submits across problems, one pending run per user and 2 s between runs, 64 KB of code and of input. Refusals say when to try again. A `client_key` per press of Submit makes retries safe: a repeat returns the first submission with 200.
- Run and Submit refuse a problem whose structure is incomplete or that lacks expected outputs (`409 not_ready`, listing what to fix). Validate and Generate outputs now refuse with the same `409 not_ready`; M2 answered `400`.
- Integrity counts (D47): typed and pasted characters and focus losses per submission, paste, blur and focus events in batches, and an HMAC of IP and user agent keyed by the session secret. Counts only, never keystroke timing; nothing is scored or flagged.
- Output generation: packs and test zips may leave out `.out` files; "Generate outputs" fills missing ones from the reference solution on the judge and "Regenerate all outputs" replaces them after a confirmation. Outputs come back through `PUT /api/judge/blob/{sha}`, accepted only for a generate job under its lease, within a budget of one per input plus 2, hash-checked, at most 16 MB; a report may name only outputs that job uploaded, and nothing is applied if the problem changed meanwhile.
- Compile cache on the judge (`compiled/` in the cache directory): keyed by language, compile command and source, 500 MB, least recently used evicted after each job, entries in use never evicted, compile timeouts and compiler out-of-memory never cached.
- Migration `0004_submissions.sql` (submissions, drafts, generations, integrity events). `0003_problems.sql` was changed before the first release (nullable `output_sha`, new job kinds, output columns in `job_results`): delete any development database created earlier (`data/podium.db`, or `/var/tmp/podium-dev` for `make dev-test`).
- New routes under `/api/workspace/`, `/api/runs/`, `/api/submissions/`, `/api/events`, `/api/admin/problems/{id}/generate` and `/generation`, and `PUT /api/judge/blob/{sha}`.
- `make sandbox-test` also runs the M3 acceptance test: AC, WA, TLE, MLE and CE submissions in all four languages, a run on samples, and outputs generated for a pack shipped without them, then validated.

### Milestone M2: problems (2026-10-18)

- Problem bank for admins and owners: list, create, edit, archive; statement editor with a live preview (Markdown, KaTeX maths, sanitised with DOMPurify).
- Problem packs: import and export of `problem.yaml`, `statement.md`, sources, an optional testlib `checker.cpp` and `tests/NN.in`/`NN.out`; strict YAML; a refused pack lists everything wrong with it at once. Packs must contain their outputs (output generation arrives in M3).
- Pack import treated as untrusted parsing: 32 MB zipped, 128 MB counted on decompressed bytes, 2,000 entries read from the zip's end record before decoding, 16 MB per file, unsafe paths and links refused, one pack operation at a time.
- Validation on the real judge: compiles and runs the reference, an optional brute force, an optional input validator and the checker on every test in isolate; fails when the reference is not accepted everywhere, the brute force disagrees, the validator rejects an input, or the reference uses more than half its time limit. The report names each failing test with program and verdict.
- "Validated" is bound to a content hash of everything validation depends on; statement and title edits keep it, any other change clears it, and a failing re-run of the same content withdraws it.
- Custom checkers with testlib: `install.sh` step `testlib` installs `testlib.h` at a pinned commit, checked by SHA-256; checkers compile with a 30 s budget and run in a fresh box.
- Judge protocol (brought forward from M3): one `jobs` queue in SQLite, `job_results`, 60 s leases renewed by reports, three attempts, per-job deadlines, blobs served only to the lease holder and re-hashed by the judge, summary computed by the server. Served on a separate loopback-only listener, `PODIUM_JUDGE_LISTEN`, with a bearer token.
- `podium-judge work` runs the worker loop; the systemd unit now starts it.
- Migration `0003_problems.sql`; new routes under `/api/admin/problems` and `/api/judge/`.
- `make sandbox-test` also runs the M2 acceptance test: the three example packs in `problems/` validate on real isolate, and a broken output fails naming the test.
- New variables: server `PODIUM_JUDGE_LISTEN`, `PODIUM_JUDGE_TOKEN`; judge `PODIUM_SERVER_URL`, `PODIUM_JUDGE_TOKEN`.

### Run modes (2026-10-18)

- `PODIUM_MODE` for both services: `testing`, `dev` or `production` (the default).
- Testing mode needs no keys: no Google client, a sign-in form for any email and role (`POST /api/auth/test-signin`), a random session secret, the public testing judge token, loopback only, and a banner on every page.
- Dev mode: Google sign-in over http, judge testing token allowed. Production: every value required, https base URL, testing token refused.
- `GET /api/auth/config` now returns `mode`.
- `make dev-test` runs server, judge and web app in testing mode (`tools/dev-stack.sh`, state in `/var/tmp/podium-dev`); `npm run test:live` runs browser tests against it with nothing mocked.

### Themes (2026-10-18)

- Ten colour themes plus System, in Light, Dark and Accessible groups, chosen from a menu in the header with a swatch for each.
- Colour-blind safe verdict colours (teal, purple, orange) as a separate setting that works with every theme.
- Preferences belong to the account (`PUT /api/me/preferences`, migration `0002_preferences.sql`) and are cleared from the browser on sign-out.
- Every theme is tested for text contrast, control borders at 3:1, verdict contrast, and the distance between the action colour and the verdicts; a browser test checks the CSS cascade gives the tested values.
- Fixed in the existing themes: light "accepted" and "partial" colours and control borders in both themes were below the contrast floor.

### Milestone M1: identity (2026-10-17)

- Google sign-in run by the server: PKCE, nonce, signed single-use state cookie, ID token signature and claims verified with the standard library.
- Email-domain check on the server; organisers and the configured owner may sign in from any domain; refusals explain what to do.
- Sessions stored by token hash, 30 days with renewal on use, `__Host-` and `Secure` cookies on https, hourly sweep of expired sessions.
- Roles owner, admin and student, read from the database on every request; `PODIUM_OWNER_EMAIL` is a permanent owner and the recovery path.
- Owner People page: add and remove organisers, manage allowed domains; the last owner cannot be removed.
- Cross-site check on state-changing API requests.
- New server variables: `PODIUM_OWNER_EMAIL`, `PODIUM_ALLOWED_DOMAINS`, `PODIUM_SESSION_SECRET`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`.

### Milestone M0: foundations (2026-10-17)

- Go module with `podium-server` and `podium-judge`, cross-compiled for Linux with `CGO_ENABLED=0`.
- Start-up validator for environment variables; `server/.env.example` and `judge/.env.example`.
- SQLite in WAL mode with numbered migrations; first migration holds users, allowed domains and sessions.
- HTTP server with `/healthz`, JSON errors, security headers, and the embedded web app.
- Judge sandbox driver on isolate 2.7: fresh box per compile and per test on a tmpfs box root, link-safe reads of box files, a memory budget across lanes, verdict classification with size-based output limits, streaming `tokens`, `exact` and `float` checkers, language table for C++17, Java 21, Python 3 and Node 22.
- Hostile-program suite (16 programs) and `podium-judge calibrate`; all contained in the local WSL2 run.
- Svelte 5 web scaffold with design tokens, light and dark themes, self-hosted Schibsted Grotesk and Fragment Mono.
- `deploy/install.sh`, systemd units, Caddyfile, Makefile and CI.
