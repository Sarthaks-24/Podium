# Integrity

How Podium looks for copying and other cheating, what it does not do, and a policy template for the owner to fill in. The reasoning lives in `docs/ARCHITECTURE.md`; this page is for organisers.

## The short version

- Podium finds **reasons to look**, never proof. Every signal is read by a person, and a person records the decision with a written reason. Nothing is automatic.
- Podium hands over evidence; the college's own process deals with the student. An organiser downloads the similar pairs as CSV and records one decision per student: **No action**, **Warning** or **Exclude from this contest**.
- Students never see a signal, a flag or a decision in Podium. An excluded student simply no longer appears in that contest's standings.
- There is **no AI detector**. No tool reliably tells AI-written code from a student's own, so Podium does not pretend to. See "AI-written code" below.

## What is recorded during a contest

Students are told all of this on the honour-code screen before they start.

| Recorded | Not recorded |
|---|---|
| Every submission and its results | Keystrokes or their timing |
| Characters typed and pasted in the editor, per submission | The text of pastes |
| Paste sizes, and when the page lost and regained focus | Webcam, microphone, screen |
| A second browser opening the same contest at the same time | Other tabs or applications (unless the exam option counts tab switches) |
| With the exam option "full screen on start", each time the student left full screen | |
| In exam mode with side panel check on (`flag` or `cover`), viewport and screen dimensions when a side panel is open in full screen (up to 5 flags per student per contest) | Screen contents, webcam, microphone |
| A keyed hash of IP address and browser (never the address itself) | The IP address in readable form |

Integrity records (including exam exits, exam signs and suspicious flags) are deleted 180 days after the contest ends. The checks' results (runs and signals) go at the same time. Decisions and their reasons are kept.

## Organisers and the record

Integrity is also about the people running the contest. A dispute about a grade has to be settled from facts, so:

- **The audit log.** Every organiser action that can change results is written to the contest's audit log with who did it and when: settings (each field, from and to), problems, "Update students now", extra time, extend, pause and resume, rejudges, the reveal, the editorial, archiving, integrity decisions, and an admin's reason to use an AI problem as written. Nothing can edit or delete a row, not even the server (database triggers refuse it). Live shows the log under History of changes, and the JSON export carries it. Store the export, and its SHA-256, off the server after each contest.
- **Only organisers and above organise.** Every organiser screen and route needs the organiser role or above (organiser, admin, owner); there are no student assistants. Contest management is scoped to the organisers listed on that contest (plus admins and the owner), and only the contest's creator, admins and the owner can change who is listed. A student gets 403 on an organiser route before any contest is read, so a student who helps run a contest has no window onto hidden tests or classmates' results. Extra time can only go to a student who took part.
- **Shared lab PCs.** Sign-in accepts only a Google sign-in from the last 5 minutes, Podium's cookie ends when the browser closes, and every session ends 12 hours after sign-in at the latest. Still: give each lab slot a browser guest profile (or a kiosk profile that is wiped on exit), and ask students to sign out of Podium and of Google before they leave. An admin or an owner can end a student's or an organiser's sessions, or disable the account, on the Dashboard (Sign-in tab); only an owner can do it to an admin or an owner; a disabled student's next request is refused and their open contest page loses its live updates within 25 seconds.

## The checks

After the contest has ended for everyone, an organiser opens **Similar code** from the contest's Results and presses **Check integrity**. It takes under a minute for a few hundred students and replaces the previous check's signals; decisions stay.

| Signal | What it finds | Strength |
|---|---|---|
| Similar code | Two students' programs share long passages after names, literals, comments and layout are ignored. Code in the reference solution or the brute force does not count, nor code shared by more than a tenth of the students who wrote in that language (at least 5), and programs under 40 tokens are skipped (everyone writes A plus B the same way). | strong at 0.9 or more of the shorter program shared **and** at least 40 shared fingerprints; moderate at 0.75 and 25; anything else listed is weak (listed from 0.6) |
| Same wrong output | Two students printed the same wrong output on the same hidden tests. Works across languages. Mistakes more than max(3, 2% of the students) share (an overflow everyone makes) and empty output are ignored. | strong on 4 or more tests, moderate on 2 or 3 |
| Hard-coded answers | A program contains a hidden test's expected output. Short outputs and small numbers are ignored, and so is any output the reference, the brute force or the statement contains (a fixed word such as IMPOSSIBLE, a constant such as 1000000000), or that the programs of more than max(3, 10% of the students) contain. | strong on 2 or more tests or a long output, moderate on one |
| Probing | Nearly identical versions of a program drew results that went back and forth on the hidden tests: someone learning the tests by trial. Compile errors and failed samples are ignored, versions are compared with the first of the run, and only flips count (a test going from accepted back to a failure, or from one failure to another); fixes that move forward never count. | strong at 10 different results, moderate at 6 |

The similarity score is the share of the shorter program found in the other, not a probability. The review page shows beside it how much code is behind it: the shared fingerprints and the shorter program's length in tokens. A high score from a short program or a textbook algorithm is weak evidence, which is why strength also needs an amount of shared code.

The page also shows each student's timeline: submissions with typed and pasted counts, large pastes, focus losses, full-screen exits, second sessions, and other students who used the same browser and network. When an exam option counts tab switches or full-screen exits, Similar code also shows a table of those counts per student, and Live shows them beside each submission. These are context, never a signal on their own: lab machines are shared, and pasting your own template is allowed.

## Reviewing and deciding

1. Read the signal: for similar code, the side-by-side view highlights what matched. Look at the timeline of both students.
2. Hand the evidence to the college's process if it deserves one: **Download similar pairs (CSV)** on Similar code lists each pair with its problem, strength and score, and both students' names, emails and submission ids.
3. Record a decision about each student it concerns, from the pair view, Similar code or a submission row in Live:

| Decision | What changes |
|---|---|
| No action | Nothing. The reason is kept. |
| Warning | Nothing on the board. The reason is kept. |
| Exclude from this contest | The student no longer appears in the standings, on Results or in the results export of that contest. |

- A reason is required (a sentence or two). Each student has one decision per contest; recording a new one replaces it, so "No action" after "Exclude from this contest" brings the student back.
- Every decision is written to the contest's audit log with who made it and when.
- An organiser who is one of the students named (a student later made an admin) never sees those signals and cannot decide about themselves.
- There is no second reviewer, no deadline and no ruling after the decision in Podium: the college's own process handles the rest. Why: no comparable platform runs a tribunal inside the contest system, and the owner chose to keep one small record, a decision and its reason (owner answer, 2026-10-26).

Signals are weakest on short problems and on problems with one natural solution. A strong similarity on a 50-line problem from two students who sit together means more than a moderate one on a textbook algorithm.

## Safe Exam Browser contests (v3.0.0)

An organiser can require Safe Exam Browser (SEB) for a contest. SEB is a locked-down browser for Windows and macOS: no other apps, no other tabs, no copy and paste with other programs unless the organiser allows it.

How a student gets in:

1. In their normal browser, signed in with Google, the student makes a **run password** on the contest page (8 to 128 characters, used once, up to 5 an hour). A new one replaces any unused one and creates a one-use 10-minute contest file link (`sebs://`) on the page.
2. They choose "Open in Safe Exam Browser" on the contest page (or open the contest `.seb` file shared by staff as a fallback), and sign in inside SEB with their college email and that run password.
3. That sign-in gives a session scoped to this contest only (its exam routes, standings, clarifications, and the student's own submission and run details for that contest). Every other route refuses it.

This is the one exception to "Google sign-in from the last 5 minutes" on this page: SEB has no other tabs, so Google sign-in cannot run inside it. The run password was made from a Google-signed-in browser a few minutes earlier, it works once, and it opens one contest.

What the SEB check rests on: the user agent token and the Config Key header. A normal browser that sends a SEB user agent can sign in. A missing or wrong key only raises a flag and marks the run "key unverified"; it never blocks the student (decision V300-71). Podium cannot prove that the browser is the real Safe Exam Browser.

Known limits of the SEB entry path:

- **Plaintext file fetch.** The one-use contest file URL (`/seb/{slug}/file/{token}/contest.seb`) is public (the token in the path is the only credential, rate limited per network address) and serves an unencrypted `.seb` XML plist containing the contest's quit URL and the unsalted SHA-256 hash of the master code. Anyone who obtains a live link before the student uses it can read the quit URL or attempt offline guesses against the master code hash.
- **Run password exposure.** Unused run passwords are stored in plain text in the database, as the student typed them, until they are used, replaced or cleared after the contest (and remain in backups until backups age out), so staff can read one out to a student who mistyped it. Each reveal writes an audit row. Anyone with database access or a contest organiser who uses reveal can read an unused run password; students are told not to reuse a password from anywhere else. A used or replaced run password is deleted.
- **Per-account login throttle.** Wrong SEB sign-in attempts add a rising in-memory delay per email address (0, 0, 2, 5, 10, 30 seconds, never a permanent lock). Someone who knows a student's email can trigger up to a 30-second wait for that student; room staff see the active wait on the Exam tab and can switch the student to browser mode if needed.

| Recorded in a SEB contest | Not recorded |
|---|---|
| Each run password's times (made, used, ended) and why it ended | The password once it is used |
| The SEB version and user agent at sign-in, shown to staff only | Screen contents, webcam, microphone |
| Whether SEB sent the expected key ("key unverified" when not) | Anything SEB itself blocks or allows on the laptop |
| When the exam page's live connection last answered (in server memory only; a restart forgets it) | |
| Each request for the contest file link: method, outcome (head_ok, served, gone or refused) and user agent. A token the server never issued is not recorded | |
| How many reconnects the student has used | |
| Flags: a sign-in page opened outside SEB, a second SEB sign-in from another device within 60 seconds, a missing or mismatched key, a sign-in again after the live connection stopped for more than 75 seconds (with the time the connection stopped) | |

SEB records, including the file link fetches, the reconnect counts and the relaunch flags, are deleted 180 days after the contest ends, with the other integrity records. The contest's SEB secrets (master code, quit path, unused run passwords and file tokens) are cleared once the contest is over.

| Deterred | Detected, for staff to read | Out of reach |
|---|---|---|
| Other apps, other tabs, copy and paste with other programs (tested on Windows and macOS) | Opening the sign-in page outside SEB | A phone, a second laptop or another person in the room |
| Second screens and virtual machines: set in the file, not yet verified on real hardware | A second SEB sign-in for the same student from another device | A student who unpacks the SEB file and imitates SEB well enough to send the right headers |
| | A SEB whose key does not match the contest's file | A student who learns the master code |
| | A sign-in again after the live connection stopped | Whether a stopped connection was a crash, a Wi-Fi drop or a quit: the server cannot tell them apart |

A sign-in again during the exam after the live connection stopped raises a flag (staff see "No signal since" a time and decide), plus it uses one reconnect when it is a relaunch with a new run password (except when the previous session was last seen before the server process started). It does not change scores or end the attempt on its own, though once all reconnects are used a further relaunch is refused until room staff give one more. Flags follow the contest's flag rule (review each, approve automatically or disagree automatically) like other suspicious flags, and staff review them in the merged Flags table on the Exam tab with a reason.

Staff can switch one student to browser mode, or turn SEB off for everyone, with a reason that goes in the audit log. A student whose laptop cannot run SEB sits the exam in their normal browser that way; their saved code stays.

Inside Safe Exam Browser, browser full-screen prompts, full-screen covers, side-panel checks and full-screen exit counting do not apply because SEB runs as a kiosk without browser full screen; other exam controls (paste and copy blocking, blocked dev tools keys, single-window claims and the ended dialog with plain exit) remain active. Students switched to browser mode still use browser full-screen tracking.

**Leaving SEB and reconnects.** Mid-exam, a student leaves SEB only through SEB's own quit icon with the master code typed by staff; there is no Leave button during an exam or SEB contest. A student who is completely done can choose **Finish exam** (confirmed in a dialog), which permanently closes further submissions and unlocks **Leave Safe Exam Browser**; staff see the student as **Finished** and can still use **Let back in** if they clicked by mistake. After Finish exam, at time up, contest over or an ended attempt, the exam page inside SEB offers "Leave Safe Exam Browser" through the contest's quit URL, which is unreachable before then. The server stores how many reconnects the student used out of their limit (default 2). A relaunch with a new run password during the exam uses one reconnect, except when the old session was last seen before the server started. Staff can give one more reconnect, which is logged. Requests for a known contest file token record their method, outcome (head_ok, served, gone or refused) and user agent (failed rows are capped per student and per contest); Config Key header checks happen at the SEB login page and login POST, not on file fetches. The master code defaults to 12 characters in groups of 4 from A to Z and 2 to 9 without 0, 1, I or O (or a custom code of at least 10 characters set before the first file download, because the `.seb` file holds its unsalted SHA-256 hash) and is shown only on the organiser sheet: anyone who learns it can quit SEB or unlock a relaunch, and Podium detects relaunches by flag and does not prevent them.

**For students.** Safe Exam Browser clears its cookies every time it starts, so a relaunch needs a new run password: make one in your normal browser, then sign in again. On a SEB contest the normal browser shows only the Safe Exam Browser steps (no honour code or Start button); the honour code and Start appear inside SEB. Returning to the contest page in a normal browser during a running exam shows a "Rejoin in Safe Exam Browser" screen with remaining reconnects ("N of M reconnects left", or "Ask room staff" at 0 left) instead of the workspace. A used or expired link tells you to make a new run password (on macOS, SEB itself shows "opening settings failed" when a used link is opened again). Your saved answers stay. If SEB shows "detected a quit URL" when you finish, that is SEB confirming the exit and it is not an error; choose Quit when you have finished. If SEB shows a red screen about reopening a locked exam, ask room staff.

## What the checks cannot see

The checks find copies that were renamed and rearranged; they do not find a copy that was rewritten in another language or hidden from the lexer. Measured on one copied 45-line C++ program (integrity review, 2026-10-18):

| Change to the copy | Score |
|---|---|
| Unused functions appended | 1.00 (extra code does not lower the score) |
| A junk statement after every line | 0.82 |
| Declarations moved | 0.98 |
| `++` rewritten as `+= 1` | 0.94 |
| Comparison operands swapped | 0.90 |
| `int` changed to `long long` | 0.78 |
| `for` loops rewritten as `while` | 0.97 |
| Translated to Java by hand | 0.70, weak |
| Translated to Python | about 0; only "same wrong output" can link it |
| The whole program inside a `#define` | was 1 token, never compared; the body of a `#define` is now read as code |
| A Python program passed to `exec('''...''')` | was 4 tokens, never compared; a string passed to `exec` or `eval` is now read as code |

Still out of reach:

- **Another language.** A program translated by hand into another language shares no fingerprints with the original.
- **Code built at run time.** A string assembled, decoded or read from input before `exec`, `eval` or a macro trick hides the code; only literals passed straight to `exec` or `eval` are read.
- **Shared templates.** Code an organiser gave the class (a starter file, a lab template) is not discounted unless it is the reference or the brute force, so students who build on the same template look alike. Podium cannot take a list of templates per contest, so read similar-code signals on templated problems with that in mind. This is a known gap. Code shared by many students (the editor's starter code among it) is dropped anyway once more than a tenth of the students in that language have it.
- **AI-written code.** See below.

## AI-written code

No tool reliably tells AI-written code from a student's own: detectors are wrong often enough to accuse honest students, and easy to fool. Podium handles it in three other ways:

- **Prevention:** every contest starts at one time for everyone; run it in a lab with an invigilator for anything that matters. The honour code states the rule, and the exam options (full screen on start, counting tab switches, blocking paste into the editor and copy out of the statement) are there when an examination wants them. All are off by default; Setup has them under Advanced.
- **Indirect evidence:** large pastes, a full score far faster than the class, and clusters of near-identical code (students who asked the same model often submit the same program).
- **Side panel flags (exam mode, v2.2.7):** when a student stays in full screen with a browser side panel open for 1 s, Podium records a suspicious flag with viewport and screen dimensions on the **Exam** tab (never counting an exit or changing scores). A flag is evidence to check with the student, never a verdict. Organisers, admins and the owner review pending flags (`Approve flag` or `Disagree with flag` with a 10 to 500 character reason); only admins and the owner can edit a submitted or automatic review. Students never see flags, states or review reasons in the product UI (their personal data export separately lists their own stored flags with dimensions and state, without staff reasons or reviewer ids).
- **Verification:** the reliable check is a conversation. Ask the student to explain their program, or to change it in front of you.

## Policy template

The owner fills this in and keeps it with the course materials. Until then Podium runs with the defaults in brackets.

1. **Allowed resources.** Own templates: [yes]. Language documentation: [yes]. Searching the web: [no]. AI assistants and code generators: [no]. Discussing with others during the contest: [no].
2. **Contest format.** Contests are run [in a lab with an invigilator]. Exam options are turned on for [examinations only].
3. **Evidence threshold.** A pair goes to the college's process when [a strong signal, or two moderate signals of different kinds, after a reviewer has read the code].
4. **Who decides.** [The department's academic integrity process] decides about the student. The organiser records the outcome in Podium as No action, Warning or Exclude from this contest, with the reason.
5. **Retention.** Integrity records are kept [180 days] after the contest; decisions and their reasons are kept.
6. **Organisers during a contest.** Setters [may not] submit to a live contest's problems; students who help run a contest are [not given] the admin role.
