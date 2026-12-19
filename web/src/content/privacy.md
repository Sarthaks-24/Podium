podium is the contest site the organisers run for programming contests. This page says what it records about you, who can see it, and how long it is kept. It describes the site as it works today.

## What podium records

- **Your account.** Your email address, your name and your profile picture address as Google sends them when you sign in, the role the organisers gave you, when you joined and when you last signed in. podium keeps Google's account number for you so that nobody else can sign in with your address.
- **Sign-ins from an address not on the list.** If someone signs in with a Google account whose address the organisers have not added, podium keeps that address, when it first and last tried and how often, so an organiser can let them in. Only the 500 most recent are kept.
- **Your sign-in sessions.** When each session started, the network address it came from and your browser's name, so the organisers can end a session that is not yours. A session ends when you close the browser or 12 hours after you sign in. If the organisers keep you signed in, or let you choose to stay signed in and you do, it lasts as the table below says instead, and you can end it by signing out.
- **Your code.** Everything you submit: the code, the language, when you sent it, the verdict and the score. When you only run your code, podium keeps a fingerprint of the code, not the code, and the input and output of that run for a short time. The editor saves a draft of your code for each problem on the server and in your browser, so it is still there after a reload or on another computer.
- **Who can read your code.** Organisers of this contest and admins can read the code you submit.
- **How you wrote it, during a contest.** For each submission, how many characters you typed and how many you pasted. While your contest is open, podium also records when you paste (the length, never the text), when you leave the page and come back, when you leave full screen, and when your account is open in two places at once. For that last check your browser keeps a random device number, and podium keeps a fingerprint of your network address and browser. Outside contests none of this is recorded.
- **Safe Exam Browser contests.** When a contest requires Safe Exam Browser, podium records your SEB runs (including the SEB version and browser user agent for staff), reconnect counts and exit state, browser-mode waivers with staff reasons, and SEB flags. Run passwords are cleared as soon as they are used; unused run passwords, file tokens, exit PINs and contest quit codes are cleared when the contest ends for everyone. Other Safe Exam Browser records and flags are deleted 180 days after the contest ends for everyone.
- **Your contests.** When you started each contest and accepted its rules, any extra time an organiser gave you and the reason they wrote for it.
- **Your questions.** Questions you ask during a contest and their answers.
- **Similar-code checks.** After a contest, an organiser can compare everyone's submissions to find code that is very alike. podium keeps what the check found and any decision an organiser records about it (no action, a warning, or excluded from the standings), with the reason.
- **Your preferences.** The theme and verdict colours you picked are kept with your account. Editor settings stay in your browser only.

podium does not record the keys you press, your screen, your camera, or anything outside its own page.

## Who can see it

- **You** see your own submissions, runs, drafts and questions.
- **Other students** see your name, your place and your scores on a contest's standings, never your email. If you ask a question and the organisers answer it for everyone, others see the question and the answer, not who asked.
- **Organisers of a contest, admins and owners** can read the code you submit and review contest activity for that contest. Unlisted organisers can read published contest statements and standings, but cannot read student code or the organiser console.
- **Admins and owners** manage the list of people who may sign in, accounts and roles, and see the record of what was done to an account and the addresses that tried to sign in.
- **Google** handles your sign-in, which asks only for your name, email and picture. podium sends nothing else to Google.
- Your code is judged on podium's own server, in a sandbox. It is never sent to an AI service. Organisers may use an AI service to draft problems; that uses the text they type, never anything about you.

## How long it is kept

<!-- retention -->

When a period ends, the server deletes the data itself. Submissions, scores, your code, decisions about similar code and the record of what organisers did are kept, so past standings do not change.

## Your choices

You can ask whoever runs this site for a copy of what podium holds about you, or to remove your account. When you ask for a copy, an owner (or an admin, if the owner allows admins to export) confirms your identity and exports your data from the People tab as a JSON file or a zip of CSV files and your submitted code. The copy covers your account and sign-in times, contest starts, extra time and points, bans, saved drafts, questions you asked, your submissions with sample test results, your battles (with other players only as a count), and integrity events and decisions; it leaves out hidden tests, staff reasons, other people's data and internal tokens. Every completed export is recorded in the site audit.

Removing your account deletes your sessions, drafts and paste and focus records, clears the reasons for any extra time and the text of your questions, and replaces your name and email with "Removed user" everywhere. Your submissions and scores stay, so past standings do not change. Backups that hold your data are deleted when their own period ends.
