#!/usr/bin/env bash
# Unit checks for deploy/install.sh that need no root, systemd or VM: the
# functions under test are cut out of the script and run against
# temporary files. Runs in Git Bash and on Linux; `make check` calls it.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
script="$here/../deploy/install.sh"
fails=0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

fail() { echo "FAIL: $*"; fails=$((fails + 1)); }
pass() { echo "ok:   $*"; }

# fn NAME: the body of one top-level function of install.sh.
fn() { sed -n "/^$1() {/,/^}/p" "$script"; }

# check_unfinished_upgrade (C1-005), run in a subshell because die exits.
run_check() {
  (
    # Read by the functions eval'd below.
    # shellcheck disable=SC2034
    LIB=/usr/local/lib/podium
    # shellcheck disable=SC2034
    PREVIOUS=$tmp/previous
    # shellcheck disable=SC2034
    MANIFEST=$tmp/MANIFEST
    # shellcheck disable=SC2034
    HERE=$tmp/unpacked-release
    mkdir -p "$HERE"
    die() { printf '%s\n' "$*"; exit 1; }
    eval "$(grep '^manifest_get()' "$script")"
    eval "$(fn upgrade_finish_command)"
    eval "$(fn check_unfinished_upgrade)"
    check_unfinished_upgrade "$1" "$tmp/podium-server"
  )
}

reset() {
  rm -rf "$tmp/previous" "$tmp/MANIFEST"
  mkdir -p "$tmp/previous"
  printf 'old binary\n' > "$tmp/podium-server"
  printf 'release=podium-v1.0.0\npodium_server_sha256=%s\n' \
    "$(sha256sum "$tmp/podium-server" | cut -d' ' -f1)" > "$tmp/MANIFEST"
}

reset
if out=$(run_check podium-v1.1.0); then pass "a first upgrade goes on"; else fail "a first upgrade was refused: $out"; fi

reset
printf 'release=podium-v1.0.0\nupgraded_to=podium-v1.1.0\n' > "$tmp/previous/MANIFEST"
printf 'new binary\n' > "$tmp/podium-server"
if out=$(run_check podium-v1.1.0); then
  fail "a rerun after step 7 failed was not refused"
elif [[ $out == *"did not finish"*"cd $tmp/unpacked-release && sudo ./install.sh upgrade-finish"*"rollback"* ]]; then
  pass "a rerun after step 7 failed names the unpacked recovery command and rollback"
else
  fail "unexpected refusal: $out"
fi

reset
printf 'release=podium-v1.0.0\nupgraded_to=podium-v1.1.0\n' > "$tmp/previous/MANIFEST"
if out=$(run_check podium-v1.1.0); then
  fail "a second run of a finished upgrade was not refused"
elif [[ $out == *"already installed"*"cd $tmp/unpacked-release && sudo ./install.sh upgrade-finish"* ]]; then
  pass "a second run of a finished upgrade names the unpacked recovery command"
else
  fail "unexpected refusal: $out"
fi

reset
printf 'release=podium-v1.0.0\nupgraded_to=podium-v1.1.0\n' > "$tmp/previous/MANIFEST"
if out=$(run_check podium-v1.2.0); then pass "the next upgrade after a finished one goes on"; else fail "the next upgrade was refused: $out"; fi

reset
printf 'release=podium-v0.9.0\n' > "$tmp/MANIFEST"
if out=$(run_check podium-v1.1.0); then pass "a MANIFEST without hashes is not refused"; else fail "a MANIFEST without hashes was refused: $out"; fi

# The upgrade calls the check before anything changes (step 1).
up=$(fn cmd_upgrade)
called=$(grep -n 'check_unfinished_upgrade' <<<"$up" | head -n1 | cut -d: -f1 || true)
stop=$(grep -n 'systemctl stop' <<<"$up" | head -n1 | cut -d: -f1 || true)
if [[ -n $called && -n $stop && $called -lt $stop ]]; then
  pass "upgrade checks for an unfinished upgrade before it stops anything"
else
  fail "cmd_upgrade must call check_unfinished_upgrade before it stops the judge"
fi

# The schema rollback gives the restored folder group write (C1-004).
rb=$(fn cmd_rollback)
restore=$(grep -n 'scratch/podium.db" "\$db"' <<<"$rb" | head -n1 | cut -d: -f1 || true)
group=$(grep -n '^ *db_group_rw_warn$' <<<"$rb" | head -n1 | cut -d: -f1 || true)
start=$(grep -n '^ *start_after_rollback$' <<<"$rb" | tail -n1 | cut -d: -f1 || true)
if [[ -n $restore && -n $group && $restore -lt $group && $group -lt $start ]]; then
  pass "rollback runs db_group_rw on the restored database before the services start"
else
  fail "cmd_rollback must call db_group_rw after restoring the database and before starting the services"
fi
if grep -q 'as_podium_install -d -m 2770 "$(dirname "$db")"' <<<"$rb"; then
  pass "rollback recreates the database folder as podium with mode 2770"
else
  fail "cmd_rollback must recreate the database folder as podium with mode 2770"
fi

# An unreadable database stops the script instead of reading as "no
# migrations", which would send a rollback down the same-schema branch.
mig() { # RUNUSER_EXIT FILE
  (
    die() { printf '%s\n' "$*"; exit 1; }
    runuser() { [[ $RC == 0 ]] && echo "0001_identity,0002_preferences"; return "$RC"; }
    RC=$1
    eval "$(fn migrations)"
    migrations "$2"
  )
}
: > "$tmp/podium.db"
if out=$(mig 0 "$tmp/podium.db") && [[ $out == "0001_identity,0002_preferences" ]]; then pass "migrations lists the applied versions"; else fail "migrations: $out"; fi
if out=$(mig 0 "$tmp/missing.db") && [[ -z $out ]]; then pass "migrations of a missing database is empty"; else fail "migrations of a missing database: $out"; fi
if out=$(mig 1 "$tmp/podium.db"); then fail "an unreadable database read as '$out'"; elif [[ $out == *"cannot read the applied migrations"* ]]; then pass "an unreadable database stops the script"; else fail "unexpected: $out"; fi
if grep -q 'is missing.*before-rollback' <<<"$rb"; then pass "rollback refuses to run without a database"; else fail "cmd_rollback must refuse when the database is missing"; fi

# Root never runs install on a path podium could have swapped for a link.
for f in step_dirs cmd_rollback; do
  if fn "$f" | grep -E '^ *install .*(/var/lib/podium/|\$\(dirname "\$db"\)|"\$db")' >/dev/null; then
    fail "$f runs install as root inside a podium folder"
  else
    pass "$f creates podium's folders as podium"
  fi
done

# A schema rollback says which erasures it undoes and writes them down
# again (C1-047); the nightly backup prunes old pre-rollback folders.
if grep -q "action = 'user_forgotten' AND at >= \$upgraded_ms" <<<"$rb" && grep -q 'podium-rollback-forget-' <<<"$rb"; then
  pass "rollback lists the forget-user erasures it undoes"
else
  fail "cmd_rollback must list user_forgotten rows newer than the backup"
fi
if grep -q 'before-rollback-\*" -mtime +"\$keep"' "$here/../deploy/backup/podium-backup"; then
  pass "podium-backup prunes db.before-rollback-* after the keep days"
else
  fail "podium-backup must prune db.before-rollback-* folders"
fi

backup="$here/../deploy/backup/podium-backup"
if grep -q '^stamp=$(date -u +%Y-%m-%dT%H%M%SZ)$' "$backup" && grep -q '\[\[ ! -e $final \]\] || die' "$backup"; then
  pass "podium-backup names each backup to the second and never reuses a folder"
else
  fail "podium-backup must name backups to the second and refuse an existing folder (C2-039)"
fi
# podium-check's stalled-judge rule (C1-048), with the server's answer and
# systemctl stubbed. Needs jq, as on the VM; skipped without it.
check="$here/../deploy/backup/podium-check"
judge_check() { # HEALTHZ_JSON
  (
    envget() { printf '%s' "$3"; }
    curl() { printf '%s' "$HEALTH"; }
    systemctl() { echo failed; }
    problem() { echo "PROBLEM $2"; }
    fine() { echo "ok $2"; }
    HEALTH=$1
    eval "$(sed -n '/^check_judge() {/,/^}/p' "$check")"
    check_judge
  )
}
if command -v jq >/dev/null; then
  out=$(judge_check '{"status":"ok","jobs_queued":3,"oldest_queued_s":900,"judge_last_claim_s":600}')
  if [[ $out == "PROBLEM judge stalled" ]]; then pass "podium-check alerts on jobs waiting with no judge claiming"; else fail "stalled judge not reported: $out"; fi
  out=$(judge_check '{"status":"ok","jobs_queued":3,"oldest_queued_s":900,"judge_last_claim_s":null}')
  if [[ $out == "PROBLEM judge stalled" ]]; then pass "podium-check alerts when no judge claimed since the start"; else fail "never-claimed judge not reported: $out"; fi
  out=$(judge_check '{"status":"ok","jobs_queued":3,"oldest_queued_s":900,"judge_last_claim_s":2}')
  if [[ $out == "ok judge" ]]; then pass "podium-check stays quiet while a judge claims (a paused contest holds jobs)"; else fail "false alarm: $out"; fi
  out=$(judge_check '{"status":"ok","jobs_queued":0,"oldest_queued_s":0,"judge_last_claim_s":null}')
  if [[ $out == "ok judge" ]]; then pass "podium-check stays quiet with an empty queue"; else fail "false alarm on an empty queue: $out"; fi
  marker=$tmp/ran
  out=$(judge_check "{\"status\":\"ok\",\"jobs_queued\":\"a[\$(touch $marker)]\",\"oldest_queued_s\":900,\"judge_last_claim_s\":\"b[\$(touch $marker)]\"}")
  if [[ -e $marker ]]; then
    fail "podium-check ran a command from /healthz"
  elif [[ $out == "PROBLEM judge state unreadable" ]]; then
    pass "podium-check refuses a queue state that is not whole numbers"
  else
    fail "unexpected answer to a non-numeric queue state: $out"
  fi
else
  echo "skip: jq not installed, podium-check's judge rule not run"
fi

# podium-check against a fake rclone on PATH (PF-7). The shim answers by
# FAKE_RCLONE: cap prints B2's daily cap refusal, fail prints another error,
# ok lists one file. A message printed inside newest_remote never reaches the
# caller (it runs in $( )), so the callers must act on the exit code.
if command -v jq >/dev/null; then
  shim=$tmp/shim; mkdir -p "$shim"
  cat > "$shim/rclone" <<'SHIM'
#!/usr/bin/env bash
case $FAKE_RCLONE in
  cap)  echo "ERROR : error listing: AccessDenied: Transaction cap exceeded (403)" >&2; exit 1 ;;
  fail) echo "ERROR : error listing: dial tcp: no such host" >&2; exit 1 ;;
  ok)   echo '[{"Path":"a","ModTime":"2026-11-07T10:00:00Z"}]' ;;
esac
SHIM
  chmod +x "$shim/rclone"
  rclone_check() { # FAKE_RCLONE_MODE FUNCTION
    (
      export PATH="$shim:$PATH" FAKE_RCLONE=$1
      set -euo pipefail
      now=$(date -u +%s) db=$tmp/none.db
      envget() { printf '%s' "${3:-x}"; }
      litestream_ready() { return 0; }
      systemctl() { return 0; }
      problem() { echo "PROBLEM $2: $3"; }
      fine() { echo "ok $2"; }
      eval "$(sed -n '/^newest_remote() {/,/^}/p' "$check")"
      eval "$(sed -n "/^$2() {/,/^}/p" "$check")"
      "$2" 2>/dev/null
    )
  }
  cap_text="Backblaze's daily transaction cap is used up; listings work again after midnight UTC (raise it in B2, Caps & Alerts)"
  for fnc in check_offsite check_litestream; do
    out=$(rclone_check cap "$fnc" || true)
    if [[ $out == *"$cap_text"* && $out != *"the key, endpoint or network"* ]]; then pass "$fnc names the daily cap, not the key"; else fail "$fnc on a cap refusal: $out"; fi
    out=$(rclone_check fail "$fnc" || true)
    if [[ $out == *"the key, endpoint or network"* && $out != *"$cap_text"* ]]; then pass "$fnc keeps the old text for another failure"; else fail "$fnc on another failure: $out"; fi
  done
  nr_rc=0; (export PATH="$shim:$PATH" FAKE_RCLONE=cap; eval "$(sed -n '/^newest_remote() {/,/^}/p' "$check")"; newest_remote x:y >/dev/null 2>&1) || nr_rc=$?
  if (( nr_rc == 2 )); then pass "newest_remote returns 2 on the cap"; else fail "newest_remote returned $nr_rc on the cap"; fi
  nr_rc=0; (export PATH="$shim:$PATH" FAKE_RCLONE=fail; eval "$(sed -n '/^newest_remote() {/,/^}/p' "$check")"; newest_remote x:y >/dev/null 2>&1) || nr_rc=$?
  if (( nr_rc == 1 )); then pass "newest_remote returns 1 on another failure"; else fail "newest_remote returned $nr_rc on another failure"; fi
  out=$( (export PATH="$shim:$PATH" FAKE_RCLONE=ok; eval "$(sed -n '/^newest_remote() {/,/^}/p' "$check")"; newest_remote x:y) )
  if [[ $out == 1794045600 ]]; then pass "newest_remote prints the newest time on success"; else fail "newest_remote printed $out"; fi
fi

# The backup folder comes from backup.env, as podium-backup reads it
# (C2-009): an upgrade under a moved PODIUM_BACKUP_DIR must find its
# pre-upgrade backup, and rollback must record that folder.
bdir_of() { # VALUE
  (
    envval() { [[ $1 == /etc/podium/backup.env && $2 == PODIUM_BACKUP_DIR ]] && echo "$BDIR"; true; }
    BDIR=$1
    eval "$(grep '^backup_dir()' "$script")"
    backup_dir
  )
}
if [[ $(bdir_of /srv/podium-backups) == /srv/podium-backups && $(bdir_of "") == /var/backups/podium ]]; then
  pass "backup_dir reads PODIUM_BACKUP_DIR and defaults to /var/backups/podium"
else
  fail "backup_dir: '$(bdir_of /srv/podium-backups)' and '$(bdir_of "")'"
fi
for f in cmd_upgrade cmd_verify step_backup; do
  if fn "$f" | grep -q '/var/backups/podium'; then
    fail "$f names /var/backups/podium instead of backup_dir"
  elif fn "$f" | grep -q 'backup_dir'; then
    pass "$f uses the configured backup folder"
  else
    fail "$f does not read backup_dir"
  fi
done

# The upgrade path (B6.2): the new MANIFEST's upgrades_from refuses an
# older or unversioned install and a downgrade. Run in a subshell because
# die exits.
path_check() { # INSTALLED_MANIFEST_LINES NEW_VERSION UPGRADES_FROM
  (
    # Read by the functions eval'd below.
    # shellcheck disable=SC2034
    LIB=/usr/local/lib/podium
    # shellcheck disable=SC2034
    MANIFEST=$tmp/installed/MANIFEST
    # shellcheck disable=SC2034
    HERE=$tmp/new
    rm -rf "$tmp/installed" "$tmp/new"
    mkdir -p "$tmp/installed" "$tmp/new"
    [[ -z $1 ]] || printf '%b' "$1" > "$tmp/installed/MANIFEST"
    printf 'version=%s\nupgrades_from=%s\n' "$2" "$3" > "$tmp/new/MANIFEST"
    die() { printf '%s\n' "$*"; exit 1; }
    eval "$(grep '^manifest_get()' "$script")"
    eval "$(grep -E '^(version_ge|is_release_version)\(\)' "$script")"
    eval "$(fn installed_version)"
    eval "$(fn check_upgrade_path)"
    check_upgrade_path
  )
}
if out=$(path_check 'release=podium-v1.3.0\nversion=v1.3.0\n' v2.0.0 v1.4.0); then
  fail "an upgrade from v1.3.0 to a release that upgrades from v1.4.0 went on"
elif [[ $out == *"runs v1.3.0"*"only from v1.4.0"* ]]; then
  pass "an upgrade from v1.3.0 is refused when the release upgrades from v1.4.0"
else
  fail "unexpected refusal: $out"
fi
if out=$(path_check 'release=podium-v1.4.0\nversion=v1.4.0\n' v2.0.0 v1.4.0); then pass "an upgrade from the oldest allowed release goes on"; else fail "an allowed upgrade was refused: $out"; fi
if out=$(path_check 'release=podium-v1.0.0\n' v1.1.0 v1.0.0); then pass "a hand-built v1.0.0 (no version line) is read from its folder name"; else fail "v1.0.0 by folder name was refused: $out"; fi
if out=$(path_check '' v1.5.0 v1.5.0); then
  fail "an upgrade over an unversioned install went on"
elif [[ $out == *"cannot tell which release is installed"* ]]; then
  pass "an upgrade over an unversioned install is refused"
else
  fail "unexpected refusal: $out"
fi
if out=$(path_check 'version=v1.5.1\n' v1.5.0 v1.5.0); then
  fail "a downgrade went on"
elif [[ $out == *"older than the installed"*"rollback"* ]]; then
  pass "a downgrade is refused and names rollback"
else
  fail "unexpected refusal: $out"
fi

# release_arch and check_arch (V3-28): a release built for one processor
# is refused on another before anything is installed.
arch_check() { # MANIFEST_LINES MACHINE_ARCH (empty lines: no MANIFEST)
  (
    die() { printf '%s\n' "$*"; exit 1; }
    eval "$(fn release_arch)"
    eval "$(fn check_arch)"
    rm -f "$tmp/arch-MANIFEST"
    [[ $1 == none ]] || printf '%b' "$1" > "$tmp/arch-MANIFEST"
    check_arch "$tmp/arch-MANIFEST" "$2"
  )
}
if out=$(arch_check 'version=v1.4.90\narch=arm64\n' arm64); then pass "an arm64 release installs on arm64"; else fail "an arm64 release was refused on arm64: $out"; fi
if out=$(arch_check 'version=v1.4.90\narch=arm64\n' amd64); then
  fail "an arm64 release went on on amd64"
elif [[ $out == *"built for arm64 but this machine is amd64"*"ARCH=amd64"* ]]; then
  pass "an arm64 release is refused on amd64 and names the build"
else
  fail "unexpected refusal: $out"
fi
if out=$(arch_check 'version=v1.4.0\n' arm64); then fail "a release without arch= went on on arm64"; else pass "a release without arch= counts as amd64"; fi
if out=$(arch_check 'version=v1.4.0\n' amd64); then pass "a release without arch= installs on amd64"; else fail "a release without arch= was refused on amd64: $out"; fi
if out=$(arch_check none arm64); then pass "a repository checkout (no MANIFEST) is not refused"; else fail "a checkout was refused: $out"; fi

# image_rejects and input_order_ok: Oracle's image rejects everything
# after ssh in INPUT, ahead of ufw's chains.
eval "$(fn image_rejects)"
eval "$(fn input_order_ok)"
oracle='-P INPUT ACCEPT
-A INPUT -m state --state RELATED,ESTABLISHED -j ACCEPT
-A INPUT -p icmp -j ACCEPT
-A INPUT -i lo -j ACCEPT
-A INPUT -p udp -m udp --sport 123 -j ACCEPT
-A INPUT -p tcp -m state --state NEW -m tcp --dport 22 -j ACCEPT
-A INPUT -j REJECT --reject-with icmp-host-prohibited
-A INPUT -j ufw-before-logging-input
-A INPUT -j ufw-before-input
-A FORWARD -j REJECT --reject-with icmp-host-prohibited
-A FORWARD -j ufw-before-logging-forward
-A OUTPUT -d 169.254.0.0/16 -j InstanceServices'
want='-A INPUT -j REJECT --reject-with icmp-host-prohibited
-A FORWARD -j REJECT --reject-with icmp-host-prohibited'
if [[ $(image_rejects "$oracle") == "$want" ]]; then pass "the image's two bare REJECT rules are found"; else fail "image_rejects found: $(image_rejects "$oracle")"; fi
ufwonly='-P INPUT DROP
-A INPUT -j ufw-before-logging-input
-A INPUT -j ufw-before-input
-A INPUT -j ufw-reject-input'
if [[ -z $(image_rejects "$ufwonly") ]]; then pass "ufw's own rules are never taken for the image's"; else fail "image_rejects matched ufw: $(image_rejects "$ufwonly")"; fi
if input_order_ok "$(grep -- '-A INPUT\|-P INPUT' <<<"$oracle")"; then fail "Oracle's INPUT passed the order check"; else pass "a REJECT ahead of http and https fails the order check"; fi
if input_order_ok "$ufwonly"; then pass "ufw alone passes the order check"; else fail "ufw alone failed the order check"; fi
opened='-A INPUT -p tcp -m state --state NEW -m tcp --dport 80 -j ACCEPT
-A INPUT -p tcp -m state --state NEW -m tcp --dport 443 -j ACCEPT
-A INPUT -p udp -m udp --dport 443 -j ACCEPT
-A INPUT -j REJECT --reject-with icmp-host-prohibited'
if input_order_ok "$opened"; then pass "http and https accepted ahead of a REJECT pass"; else fail "accepts ahead of a REJECT failed the order check"; fi

# v4 NB: the installer makes one judge token for both new env files, keeps
# an existing one on a re-run, and never prints it.
eval "$(grep '^envval()' -A3 "$script")"
eval "$(fn shared_judge_token)"
eval "$(fn put_judge_token)"
envdir=$tmp/etc-podium
mkdir -p "$envdir"
t1=$(shared_judge_token "$envdir")
t2=$(shared_judge_token "$envdir")
if [[ $t1 =~ ^[0-9a-f]{64}$ && $t1 != "$t2" ]]; then pass "a new judge token is 32 random bytes as hex"; else fail "new judge token: '${#t1}' characters, repeat equal: $([[ $t1 == "$t2" ]] && echo yes || echo no)"; fi
printf 'PODIUM_MODE=production\nPODIUM_JUDGE_TOKEN=change-me\nPODIUM_LOG_LEVEL=info\n' > "$envdir/server.env"
cp "$envdir/server.env" "$envdir/judge.env"
JUDGE_TOKEN=$t1 put_judge_token "$envdir/server.env"
JUDGE_TOKEN=$t1 put_judge_token "$envdir/judge.env"
if [[ $(envval "$envdir/server.env" PODIUM_JUDGE_TOKEN) == "$t1" && $(envval "$envdir/judge.env" PODIUM_JUDGE_TOKEN) == "$t1" ]]; then
  pass "both new env files get the same judge token"
else
  fail "the two env files' judge tokens differ"
fi
if [[ $(envval "$envdir/server.env" PODIUM_MODE) == production && $(envval "$envdir/server.env" PODIUM_LOG_LEVEL) == info && ! -e $envdir/server.env.tmp ]]; then
  pass "writing the token keeps the other lines and leaves no temporary copy"
else
  fail "put_judge_token changed other lines or left server.env.tmp"
fi
if [[ $(shared_judge_token "$envdir") == "$t1" ]]; then pass "a re-run keeps the token the judge already holds"; else fail "a re-run made a new judge token"; fi
rm "$envdir/server.env"
if [[ $(shared_judge_token "$envdir") == "$t1" ]]; then pass "a re-run with only judge.env left keeps its token"; else fail "judge.env's token was not kept"; fi
if fn step_dirs | grep -E '(echo|printf|log)[^#]*JUDGE_TOKEN' >/dev/null || fn put_judge_token | grep -E 'awk .*\$JUDGE_TOKEN|sed .*JUDGE_TOKEN' >/dev/null; then
  fail "the judge token is printed or put on a command line"
else
  pass "the judge token is never printed and never on a command line"
fi
if fn step_dirs | grep -q 'install -o root -g root -m 600 "$(example_for "$svc")"' && fn put_judge_token | grep -q 'install -m 600 /dev/null'; then
  pass "both env files and the temporary copy are mode 600"
else
  fail "an env file or the temporary copy is not created mode 600"
fi
if fn checklist | grep -q 'the same$' || ! fn checklist | grep -q 'token is already set'; then fail "the first-run checklist still asks for the judge token"; else pass "the first-run checklist no longer asks for the judge token"; fi

# check-litestream-env (the podium-litestream ExecStartPre): a bucket
# folder with a leading or trailing slash is refused, a plain one passes.
envcheck="$here/../deploy/backup/check-litestream-env"
lsenv() { # PATH_VALUE
  env -i PATH="$PATH" LITESTREAM_ACCESS_KEY_ID=k LITESTREAM_SECRET_ACCESS_KEY=s \
    PODIUM_BACKUP_BUCKET=b PODIUM_BACKUP_PATH="$1" \
    PODIUM_BACKUP_ENDPOINT=https://s3.example.invalid PODIUM_BACKUP_REGION=r \
    bash "$envcheck" >/dev/null 2>&1
}
if lsenv podium; then pass "check-litestream-env accepts a plain bucket folder"; else fail "check-litestream-env refuses PODIUM_BACKUP_PATH=podium"; fi
for v in /podium podium/ /; do
  if lsenv "$v"; then fail "check-litestream-env accepts PODIUM_BACKUP_PATH=$v"; else pass "check-litestream-env refuses PODIUM_BACKUP_PATH=$v"; fi
done

# Under pipefail, systemctl piped into head dies of SIGPIPE when head exits
# before systemctl writes its footer, and set -e ends the script without a
# word: an upgrade stopped after step 5's backup timer (2026-11-04).
if grep -nE '^[^#]*systemctl[^|#]*\|[[:space:]]*head' "$script"; then
  fail "install.sh pipes systemctl into head, which can end the script silently under pipefail"
else
  pass "install.sh never pipes systemctl into head"
fi

# add_repo (S1): a signing key whose fingerprint is not the expected one is
# removed and the install stops. The key is a throwaway made here.
export GNUPGHOME=$tmp/gnupg
mkdir "$GNUPGHOME"
chmod 700 "$GNUPGHOME" 2>/dev/null || true
mkkey() { # NAME: writes $tmp/NAME.asc, prints its fingerprint
  gpg --batch --quiet --pinentry-mode loopback --passphrase '' --quick-gen-key "$1 <$1@example.invalid>" ed25519 sign never 2>/dev/null
  gpg --batch --armor --export "$1@example.invalid" > "$tmp/$1.asc" 2>/dev/null
  gpg --batch --with-colons --list-keys "$1@example.invalid" 2>/dev/null | awk -F: '/^fpr:/ { print $10; exit }'
}
good_fp=$(mkkey good)
other_fp=$(mkkey other)
add_repo_try() { # KEYFILE_TO_SERVE EXPECTED_FP PRESEED(yes|no)
  (
    die() { printf '%s\n' "$*"; exit 1; }
    APT_KEYRINGS=$tmp/apt/keyrings APT_SOURCES=$tmp/apt/sources
    rm -rf "$tmp/apt"; mkdir -p "$APT_SOURCES"
    if [[ $3 == yes ]]; then mkdir -p "$APT_KEYRINGS"; cp "$1" "$APT_KEYRINGS/repo.asc"; fi
    curl() { cp "$tmp/served.asc" "${@: -1}"; }
    cp "$1" "$tmp/served.asc"
    eval "$(fn add_repo)"
    add_repo repo https://repo.example.invalid/key.asc "$2" "deb [signed-by=$APT_KEYRINGS/repo.asc] https://repo.example.invalid stable main"
    test -s "$APT_SOURCES/repo.list"
  )
}
if [[ -n $good_fp && -n $other_fp && $good_fp != "$other_fp" ]]; then
  if out=$(add_repo_try "$tmp/good.asc" "$good_fp" no); then pass "add_repo accepts a key with the expected fingerprint and writes the source"; else fail "add_repo refused the right key: $out"; fi
  if out=$(add_repo_try "$tmp/good.asc" "$other_fp" no); then
    fail "add_repo accepted a key with the wrong fingerprint"
  elif [[ $out == *"not the expected $other_fp"* && ! -e $tmp/apt/keyrings/repo.asc && ! -e $tmp/apt/sources/repo.list ]]; then
    pass "add_repo stops on a wrong fingerprint, removes the key and writes no source"
  else
    fail "unexpected add_repo result for a wrong fingerprint: $out"
  fi
  if out=$(add_repo_try "$tmp/good.asc" "$other_fp" yes); then fail "add_repo trusted an old key file with the wrong fingerprint"; else pass "add_repo checks a key file that was already there"; fi
else
  fail "could not make throwaway gpg keys for the add_repo test"
fi
# install.sh runs under set -euo pipefail, and errexit is off inside an if or
# ||, so this case runs add_repo in a script of its own with the same flags.
printf 'this is not a key
' > "$tmp/notkey.asc"
cat > "$tmp/strict.sh" <<STRICT
set -euo pipefail
die() { printf '%s
' "\$*"; exit 1; }
APT_KEYRINGS=$tmp/apt/keyrings APT_SOURCES=$tmp/apt/sources
rm -rf "$tmp/apt"; mkdir -p "\$APT_SOURCES"
curl() { cp "$tmp/notkey.asc" "\${@: -1}"; }
$(fn add_repo)
add_repo repo https://repo.example.invalid/key.asc $good_fp "deb x"
STRICT
out=$(bash "$tmp/strict.sh" 2>&1 || true)
if [[ $out == *"not the expected $good_fp"* && ! -e $tmp/apt/keyrings/repo.asc && ! -e $tmp/apt/sources/repo.list ]]; then
  pass "add_repo removes a download that is not a key and says so"
else
  fail "add_repo on a download that is not a key: '$out' (key file left: $([[ -e $tmp/apt/keyrings/repo.asc ]] && echo yes || echo no))"
fi
for site in 'add_repo nodesource' 'add_repo isolate' 'add_repo caddy'; do
  if grep -Eq "$site https://[^ ]+ [0-9A-F]{40} " "$script"; then pass "$site passes a 40-character fingerprint"; else fail "$site has no expected fingerprint"; fi
done

# PF-13: an upgrade keeps the running slice drop-in and judge unit for
# rollback, installs the new ones, and a rollback puts the old ones back.
# The functions are run with their /etc and /usr paths moved under a fake
# root; nothing outside $tmp changes.
root=$tmp/root
rel=$tmp/release
inroot() { fn "$1" | sed -e "s|/etc/systemd/system|$root/etc/systemd/system|g" -e "s|/usr/local/bin|$root/usr/local/bin|g"; }
carry() { # runs install_app_files, keep_previous_units or restore_previous_files
  (
    die() { printf '%s
' "$*"; exit 1; }
    systemctl() { :; }
    build_pch() { echo built >> "$tmp/pch.log"; }
    build_java_cds() { echo built >> "$tmp/cds.log"; }
    id() { return 1; }
    db_path() { echo "$tmp/none/podium.db"; }
    HERE=$rel LIB=$root/usr/local/lib/podium PREVIOUS=$tmp/prev
    eval "$(grep '^SLICE_DROPIN=' "$script")"
    eval "$(sed -n '/^UNITS=(/,/)$/p' "$script")"
    eval "$(inroot install_app_files)"
    eval "$(inroot keep_previous_units)"
    eval "$(inroot keep_previous_reset)"
    eval "$(inroot restore_previous_files)"
    "$@"
  )
}
rm -rf "$root" "$rel" "$tmp/prev"
mkdir -p "$root/etc/systemd/system/isolate.slice.d" "$root/usr/local/bin" "$rel/bin" "$rel/backup" "$rel/systemd/isolate.slice.d" "$tmp/prev/bin" "$tmp/prev/systemd"
for u in podium-server.service podium-judge.service podium-alert@.service; do
  echo "$u old" > "$root/etc/systemd/system/$u"
  echo "$u new" > "$rel/systemd/$u"
done
echo "User=nobody" > "$root/etc/systemd/system/podium-litestream.service"
echo "slice old" > "$root/etc/systemd/system/isolate.slice.d/podium.conf"
echo "slice new" > "$rel/systemd/isolate.slice.d/podium.conf"
for b in podium-server podium-judge; do echo new > "$rel/bin/$b"; echo old > "$tmp/prev/bin/$b"; done
mkdir -p "$root/usr/local/lib/podium"
echo "reset old" > "$root/usr/local/lib/podium/reset-boxes"
echo "reset new" > "$rel/reset-boxes"; echo alert > "$rel/backup/podium-alert"; echo script > "$rel/install.sh"
carry keep_previous_units "$tmp/prev/systemd"
carry keep_previous_reset "$tmp/prev"
carry install_app_files
if [[ $(cat "$tmp/prev/systemd/isolate.slice.d/podium.conf") == "slice old" && $(cat "$tmp/prev/systemd/podium-judge.service") == "podium-judge.service old" ]]; then
  pass "an upgrade keeps the running slice drop-in and judge unit for rollback"
else
  fail "the previous slice drop-in or judge unit was not kept"
fi
if [[ $(cat "$root/etc/systemd/system/isolate.slice.d/podium.conf") == "slice new" && $(cat "$root/etc/systemd/system/podium-judge.service") == "podium-judge.service new" ]]; then
  pass "an upgrade installs the new slice drop-in and judge unit"
else
  fail "install_app_files did not install the slice drop-in and judge unit"
fi
# The pre-start step is part of the release: the new judge binary has the
# "size" subcommand it calls, the old one does not, so an upgrade keeps the
# old step and a rollback puts it back with the old binary.
if [[ $(cat "$tmp/prev/reset-boxes") == "reset old" ]]; then
  pass "an upgrade keeps the running pre-start step for rollback"
else
  fail "the previous reset-boxes was not kept"
fi
if [[ $(cat "$root/usr/local/lib/podium/reset-boxes") == "reset new" ]]; then
  pass "an upgrade installs the new pre-start step"
else
  fail "install_app_files did not install the new reset-boxes"
fi

# J5: install and upgrade both go through install_app_files, which builds
# the precompiled header; a build that fails is a warning, never a stop, and
# a rollback does not touch the header directory.
if [[ -f $tmp/pch.log ]]; then pass "install_app_files builds the precompiled header (install and upgrade)"; else fail "install_app_files did not call build_pch"; fi
mkdir -p "$tmp/fakebin"
eval "$(fn build_pch | sed "s|/usr/local/bin|$tmp/fakebin|g")"
printf '#!/bin/sh\necho "$@" > "%s/pch.args"\nexit 0\n' "$tmp" > "$tmp/fakebin/podium-judge"; chmod +x "$tmp/fakebin/podium-judge"
build_pch
if [[ $(cat "$tmp/pch.args") == "pch build" ]]; then pass "build_pch runs 'podium-judge pch build'"; else fail "build_pch ran: $(cat "$tmp/pch.args" 2>/dev/null)"; fi
printf '#!/bin/sh\nexit 1\n' > "$tmp/fakebin/podium-judge"
if out=$(build_pch 2>&1) && [[ $out == *"warning: the precompiled header was not built"* ]]; then pass "a failed header build is a warning, not a stop"; else fail "a failed header build stopped the install: $out"; fi
if fn restore_previous_files | grep -qi 'podium-pch'; then fail "restore_previous_files touches the header directory"; else pass "a rollback leaves the header directory alone"; fi

# A4: install_app_files also builds the Java class archive; a failed build is
# a warning, never a stop, and a rollback leaves the archive directory alone.
if [[ -f $tmp/cds.log ]]; then pass "install_app_files builds the Java class archive (install and upgrade)"; else fail "install_app_files did not call build_java_cds"; fi
eval "$(fn build_java_cds | sed "s|/usr/local/bin|$tmp/fakebin|g")"
printf '#!/bin/sh\necho "$@" > "%s/cds.args"\nexit 0\n' "$tmp" > "$tmp/fakebin/podium-judge"; chmod +x "$tmp/fakebin/podium-judge"
build_java_cds
if [[ $(cat "$tmp/cds.args") == "cds build" ]]; then pass "build_java_cds runs 'podium-judge cds build'"; else fail "build_java_cds ran: $(cat "$tmp/cds.args" 2>/dev/null)"; fi
printf '#!/bin/sh\nexit 1\n' > "$tmp/fakebin/podium-judge"
if out=$(build_java_cds 2>&1) && [[ $out == *"warning: the Java class archive was not built"* ]]; then pass "a failed Java class archive build is a warning, not a stop"; else fail "a failed Java class archive build stopped the install: $out"; fi
if fn restore_previous_files | grep -qi 'podium-java-cds'; then fail "restore_previous_files touches the Java class archive directory"; else pass "a rollback leaves the Java class archive directory alone"; fi

carry restore_previous_files
if [[ $(cat "$root/etc/systemd/system/isolate.slice.d/podium.conf") == "slice old"&& $(cat "$root/etc/systemd/system/podium-judge.service") == "podium-judge.service old" ]]; then
  pass "a rollback puts the old slice drop-in and judge unit back"
else
  fail "restore_previous_files did not bring back the slice drop-in and judge unit"
fi
if [[ $(cat "$root/usr/local/lib/podium/reset-boxes") == "reset old" ]]; then
  pass "a rollback puts the old pre-start step back with the old judge binary"
else
  fail "restore_previous_files left the new reset-boxes with the old judge binary"
fi
if fn cmd_upgrade | grep -q 'keep_previous_reset "$PREVIOUS.new"'; then pass "cmd_upgrade keeps the pre-start step through keep_previous_reset"; else fail "cmd_upgrade must call keep_previous_reset"; fi
if fn cmd_upgrade | grep -q 'keep_previous_units "\$PREVIOUS.new/systemd"'; then pass "cmd_upgrade keeps the units and the slice drop-in through keep_previous_units"; else fail "cmd_upgrade must call keep_previous_units"; fi

# C4: acceptance stops writers before the migration and resumes services in order.
run_upgrade_accept_order() (
  local calls="$tmp/c4-upgrade.calls" fakebin="$tmp/c4-bin"
  mkdir -p "$fakebin"
  : > "$calls"
  export CALLS="$calls"
  export PATH="$fakebin:$PATH"
  export LIB="$tmp/lib"
  export PREVIOUS="$tmp/previous"
  mkdir -p "$PREVIOUS"
  printf 'upgraded_to=test-release\n' > "$PREVIOUS/MANIFEST"
  systemctl() {
    printf 'systemctl %s\n' "$*" >> "$CALLS"
    if [[ $1 == is-active ]]; then echo inactive; fi
    [[ $1 != is-active ]]
  }
  chgrp() { :; }
  runuser() {
    [[ $1 == -u && $2 == podium && $3 == -- ]] || return 99
    shift 3
    "$@"
  }
  log() { :; }
  envval() { :; }
  wait_healthz() { printf 'health\n' >> "$CALLS"; }
  litestream_configured() { return 0; }
  db_group_rw() { :; }
  write_manifest() { :; }
  cmd_verify() { :; }
  release_name() { echo test-release; }
  podium-server() { printf 'podium-server %s\n' "$*" >> "$CALLS"; }
  export -f systemctl chgrp runuser log envval wait_healthz litestream_configured db_group_rw write_manifest cmd_verify release_name podium-server
  local db="$tmp/podium.db" ids="$tmp/ids.txt"
  echo 1 > "$ids"
  eval "$(fn upgrade_accept_step)"
  eval "$(fn stop_upgrade_units)"
  eval "$(fn upgrade_units_stopped)"
  eval "$(fn upgrade_recovery_message)"
  eval "$(fn finish_upgrade)"
  upgrade_accept_step "$db" "$tmp/backup" test-release "$ids" "Accept these drafts" owner@college.edu >/dev/null
  cat "$CALLS"
)

if ! grep -q 'upgrade_accept_step' <(fn cmd_upgrade); then
  fail "cmd_upgrade does not route the acceptance flags through step 6"
else
  if fn cmd_upgrade | grep -Eq '^[[:space:]]+finish_upgrade "\$backup" "\$release"$'; then pass "upgrades without acceptance flags keep the existing finish path"; else fail "cmd_upgrade changed the no-accept finish path"; fi
  if calls=$(run_upgrade_accept_order); then
    private_ids=$(grep -o -- '-ids [^ ]*' <<<"$calls" | head -n1); private_ids=${private_ids#-ids }
    expected="systemctl stop podium-backup.timer
systemctl stop podium-litestream.service podium-server.service
systemctl is-active podium-server.service
systemctl is-active podium-litestream.service
systemctl is-active podium-backup.service
podium-server accept-ai-drafts -db $tmp/podium.db -ids $private_ids -reason Accept these drafts -by owner@college.edu -migrate -tests /var/lib/podium/tests
podium-server battle-ai-drafts -db $tmp/podium.db -ids $private_ids
systemctl start podium-server.service
health
systemctl start podium-judge.service
systemctl start podium-litestream.service
systemctl start podium-backup.timer"
    if [[ -n $private_ids && $private_ids != "$tmp/ids.txt" && ! -e $private_ids && $calls == "$expected" ]]; then pass "upgrade acceptance and finish follow the required call order, on a private ids copy that is removed"; else fail "upgrade acceptance order was: $calls"; fi
  else
    fail "upgrade acceptance call-order harness failed: $calls"
  fi
fi

parse_accept_options() (
  eval "$(fn parse_accept_flags)"
  UPGRADE_ACCEPT_IDS=
  UPGRADE_ACCEPT_REASON=
  UPGRADE_ACCEPT_BY=
  parse_accept_flags --accept-reason "Reviewed for contest" --accept-by owner@college.edu --accept-ai-drafts "$tmp/ids.txt"
  printf '%s\n%s\n%s\n' "$UPGRADE_ACCEPT_IDS" "$UPGRADE_ACCEPT_REASON" "$UPGRADE_ACCEPT_BY"
)
if parsed=$(parse_accept_options) && [[ $parsed == "$tmp/ids.txt
Reviewed for contest
owner@college.edu" ]]; then
  pass "upgrade accepts all three acceptance options in any order"
else
  fail "upgrade option parsing returned: $parsed"
fi

reject_partial_accept_options() (
  eval "$(fn parse_accept_flags)"
  die() { echo "$*"; exit 1; }
  parse_accept_flags --accept-ai-drafts "$tmp/ids.txt"
)
if out=$(reject_partial_accept_options 2>&1); then
  fail "upgrade accepted an incomplete set of acceptance options"
else
  code=$?
  if [[ $code == 1 && $out == *"provide --accept-ai-drafts, --accept-reason and --accept-by together"* ]]; then pass "upgrade rejects incomplete acceptance options"; else fail "partial acceptance options returned exit $code: $out"; fi
fi

reject_missing_ids_file() (
  eval "$(fn parse_accept_flags)"
  die() { echo "$*"; exit 1; }
  parse_accept_flags --accept-ai-drafts "$tmp/no-such-ids.txt" --accept-reason "Reviewed for contest" --accept-by owner@college.edu
)
if out=$(reject_missing_ids_file 2>&1); then
  fail "upgrade accepted an ids file that does not exist"
else
  code=$?
  if [[ $code == 1 && $out == *"cannot read the ids file $tmp/no-such-ids.txt. Nothing changed."* ]]; then pass "upgrade refuses an unreadable ids file before step 1"; else fail "missing ids file returned exit $code: $out"; fi
fi

rb_c4=$(fn cmd_rollback)
rb_start=$(fn start_after_rollback)
ls_start_line=$(grep -nF 'systemctl start podium-litestream.service || true' <<<"$rb_start" | head -n1 | cut -d: -f1 || true)
bt_start_line=$(grep -nF 'systemctl start podium-backup.timer || true' <<<"$rb_start" | head -n1 | cut -d: -f1 || true)
start_calls=$(grep -c '^ *start_after_rollback$' <<<"$rb_c4" || true)
if [[ -n $ls_start_line && -n $bt_start_line && $bt_start_line -gt $ls_start_line && $start_calls -eq 2 ]]; then
  pass "rollback starts the backup timer after Litestream in both branches"
else
  fail "rollback must restart the backup timer after Litestream"
fi

run_printed_upgrade_finish() (
  local calls="$tmp/c4-printed-resume.calls"
  : > "$calls"
  export CALLS="$calls"
  export LIB="$tmp/lib"
  export PREVIOUS="$tmp/previous-printed-resume"
  mkdir -p "$PREVIOUS" "$tmp/test-release"
  printf 'upgraded_to=test-release\n' > "$PREVIOUS/MANIFEST"
  HERE="$tmp/test-release"
  echo 1 > "$tmp/ids.txt"
  systemctl() { printf 'systemctl %s\n' "$*" >> "$CALLS"; if [[ $1 == is-active ]]; then echo inactive; fi; [[ $1 != is-active ]]; }
  chgrp() { :; }
  runuser() { [[ $1 == -u && $2 == podium && $3 == -- ]] || return 99; shift 3; "$@"; }
  envval() { :; }
  db_path() { printf '%s\n' "$tmp/podium.db"; }
  release_name() { basename "$HERE"; }
  manifest_get() { sed -n "s/^$2=//p" "$1" | head -n1; }
  podium-server() { printf 'podium-server %s\n' "$*" >> "$CALLS"; }
  finish_upgrade() { printf 'finish_upgrade %s\n' "$*" >> "$CALLS"; }
  sudo() {
    [[ $1 == ./install.sh && $2 == upgrade-finish ]] || return 99
    HERE=$PWD
    shift 2
    cmd_upgrade_finish "$@"
  }
  eval "$(fn parse_accept_flags)"
  eval "$(fn cmd_upgrade_finish)"
  eval "$(fn stop_upgrade_units)"
  eval "$(fn upgrade_units_stopped)"
  eval "$(fn upgrade_accept_step)"
  eval "$(fn upgrade_recovery_message)"
  eval "$(fn release_name)"
  if eval "$1"; then code=0; else code=$?; fi
  cat "$CALLS"
  return "$code"
)

run_upgrade_accept_lock_refused() (
  local calls="$tmp/c4-lock-refused.calls"
  : > "$calls"
  export CALLS="$calls"
  export LIB="$tmp/lib"
  export HERE="$tmp/test-release"
  mkdir -p "$HERE"
  echo 1 > "$tmp/ids.txt"
  systemctl() { printf 'systemctl %s\n' "$*" >> "$CALLS"; if [[ $1 == is-active ]]; then echo inactive; fi; [[ $1 != is-active ]]; }
  chgrp() { :; }
  runuser() { [[ $1 == -u && $2 == podium && $3 == -- ]] || return 99; shift 3; "$@"; }
  envval() { :; }
  podium-server() { echo "something has the database open (podium-server or Litestream)"; return 2; }
  eval "$(fn upgrade_finish_command)"
  eval "$(fn upgrade_recovery_message)"
  eval "$(fn stop_upgrade_units)"
  eval "$(fn upgrade_units_stopped)"
  eval "$(fn upgrade_accept_step)"
  if upgrade_accept_step "$tmp/podium.db" "$tmp/backup" test-release "$tmp/ids.txt" "Reviewed for next season" owner@college.edu; then code=0; else code=$?; fi
  printf 'result=%s\n' "$code"
)
if out=$(run_upgrade_accept_lock_refused); then
  state='Stopped now: podium-server, podium-judge, podium-litestream (backups to B2 are paused), podium-backup.timer. The site is down.'
  resume=$(sed -n 's/^To finish: //p' <<<"$out")
  if [[ $out == "$state"* && $out == *"result=2"* && $resume == "cd $tmp/test-release && sudo ./install.sh upgrade-finish "* ]]; then
    calls=$(run_printed_upgrade_finish "$resume") || calls=
    if [[ $calls == *"podium-server accept-ai-drafts"* && $calls == *"-ids "* && $calls == *"-reason Reviewed for next season"* && $calls == *"-by owner@college.edu"* && $calls != *"upgrade-finish is only for the unpacked release recorded"* ]]; then
      pass "a refused accept prints and runs the exact unpacked-release recovery command"
    else
      fail "the printed recovery command did not reach accept-ai-drafts: $calls"
    fi
  else
    fail "a refused accept recovery message was: $out"
  fi
else
  fail "the lock-refusal harness failed: $out"
fi

# C-review: private ids copy and the activating state.
run_accept_case() (
  local calls="$tmp/cr-$1.calls" state=$2 ids=$3
  : > "$calls"
  export CALLS="$calls" STATE="$state"
  systemctl() {
    printf 'systemctl %s
' "$*" >> "$CALLS"
    if [[ $1 == is-active ]]; then if [[ $2 == podium-backup.service ]]; then echo "$STATE"; else echo inactive; fi; fi
    [[ $1 != is-active ]]
  }
  chgrp() { :; }
  runuser() { shift 3; "$@"; }
  envval() { :; }
  podium-server() { printf 'podium-server %s
' "$*" >> "$CALLS"; }
  finish_upgrade() { :; }
  export LIB="$tmp/lib" HERE="$tmp/test-release"
  eval "$(fn upgrade_finish_command)"
  eval "$(fn upgrade_recovery_message)"
  eval "$(fn stop_upgrade_units)"
  eval "$(fn upgrade_units_stopped)"
  eval "$(fn upgrade_accept_step)"
  if upgrade_accept_step "$tmp/podium.db" "$tmp/backup" test-release "$ids" "Reviewed" owner@college.edu; then code=0; else code=$?; fi
  cat "$CALLS"
  printf 'result=%s
' "$code"
)
echo 1 > "$tmp/ids.txt"
out=$(run_accept_case a activating "$tmp/ids.txt" 2>&1)
if [[ $out == *"result=2"* && $out != *"podium-server accept-ai-drafts"* && $out == *"To finish: "*"$tmp/ids.txt"* ]]; then pass "a running backup (activating) stops the accept step before podium-server"; else fail "activating backup case: $out"; fi
out=$(run_accept_case b inactive "$tmp/ids.txt" 2>&1)
if [[ $out == *"result=0"* && $out == *"podium-server accept-ai-drafts"* && $out != *"-ids $tmp/ids.txt"* ]]; then pass "podium-server reads a private copy, not the owner's ids path"; else fail "private copy case: $out"; fi
out=$(run_accept_case c inactive "$tmp/missing-ids.txt" 2>&1)
if [[ $out == *"result=2"* && $out == *"$tmp/missing-ids.txt"* && $out != *"systemctl stop"* ]]; then pass "a missing ids file refuses with exit 2 before stopping anything"; else fail "missing ids case: $out"; fi

run_accept_unexpected_exit() (
  local calls="$tmp/c4-unexpected.calls"
  : > "$calls"
  export CALLS="$calls" LIB="$tmp/lib" HERE="$tmp/test-release"
  systemctl() {
    printf 'systemctl %s\n' "$*" >> "$CALLS"
    if [[ $1 == is-active ]]; then echo inactive; fi
    return 0
  }
  chgrp() { :; }
  runuser() { shift 3; "$@"; }
  envval() { :; }
  podium-server() {
    printf 'podium-server %s\n' "$*" >> "$CALLS"
    if [[ $1 == accept-ai-drafts ]]; then echo "killed"; return 137; fi
    return 0
  }
  finish_upgrade() { printf 'finish_upgrade\n' >> "$CALLS"; }
  eval "$(fn upgrade_finish_command)"
  eval "$(fn upgrade_recovery_message)"
  eval "$(fn stop_upgrade_units)"
  eval "$(fn upgrade_units_stopped)"
  eval "$(fn upgrade_accept_step)"
  if upgrade_accept_step "$tmp/podium.db" "$tmp/backup" test-release "$tmp/ids.txt" "Reviewed" owner@college.edu; then code=0; else code=$?; fi
  cat "$CALLS"
  printf 'result=%s\n' "$code"
)
out=$(run_accept_unexpected_exit 2>&1)
if [[ $out == *"result=2"* && $out == *"exit 137"* && $out != *"finish_upgrade"* && $out != *"start the old release"* ]]; then
  pass "unexpected accept-ai-drafts exit code stops with recovery and never prints start the old release"
else
  fail "unexpected accept-ai-drafts exit code case: $out"
fi

run_upgrade_finish_active() (
  local calls="$tmp/c4-finish-active.calls"
  : > "$calls"
  export CALLS="$calls"
  export LIB="$tmp/lib"
  export PREVIOUS="$tmp/previous-active"
  mkdir -p "$PREVIOUS"
  printf 'upgraded_to=test-release\n' > "$PREVIOUS/MANIFEST"
  release_name() { echo test-release; }
  manifest_get() { sed -n "s/^$2=//p" "$1" | head -n1; }
  systemctl() { printf 'systemctl %s\n' "$*" >> "$CALLS"; return 0; }
  die() { echo "$*"; return 1; }
  eval "$(fn parse_accept_flags)"
  eval "$(fn cmd_upgrade_finish)"
  cmd_upgrade_finish --accept-ai-drafts "$tmp/ids.txt" --accept-reason "Accept these drafts" --accept-by owner@college.edu
)
if out=$(run_upgrade_finish_active 2>&1); then
  fail "upgrade-finish continued while podium-server was active"
else
  code=$?
  calls=$(cat "$tmp/c4-finish-active.calls")
  if [[ $code == 2 && $calls == 'systemctl is-active --quiet podium-server.service' && $out == *"podium-server is running. Stop it with sudo systemctl stop podium-server, or roll back with sudo ./install.sh rollback."* ]]; then
    pass "upgrade-finish exits 2 without other calls while the server is active"
  else
    fail "upgrade-finish active-server result was exit $code, calls '$calls', output '$out'"
  fi
fi

# RC-3 (C4): rolling back before migrations ran must still start Litestream and
# the backup timer, because step 6 stopped them before accept-ai-drafts ran.
run_rollback_same_schema() (
  local calls="$tmp/c4-rollback-same.calls"
  : > "$calls"
  export CALLS="$calls"
  export PREVIOUS="$tmp/prev-same" MANIFEST="$tmp/manifest-same"
  rm -rf "$PREVIOUS" "$PREVIOUS".rolled-back-* "$MANIFEST"
  mkdir -p "$PREVIOUS/bin"
  : > "$PREVIOUS/bin/podium-server"
  : > "$PREVIOUS/bin/podium-judge"
  printf 'release=podium-v2.2.0\nmigrations_before_upgrade=0001,0019\nbackup_before_upgrade=%s\n' "$tmp/bak" > "$PREVIOUS/MANIFEST"
  : > "$tmp/podium-same.db"
  db_path() { echo "$tmp/podium-same.db"; }
  migrations() { echo "0001,0019"; }
  log() { :; }
  die() { echo "$*"; return 1; }
  restore_previous_files() { printf 'restore_previous_files\n' >> "$CALLS"; }
  wait_healthz() { printf 'wait_healthz\n' >> "$CALLS"; return 0; }
  litestream_configured() { return 0; }
  cmd_verify() { printf 'cmd_verify\n' >> "$CALLS"; return 0; }
  systemctl() { printf 'systemctl %s\n' "$*" >> "$CALLS"; return 0; }
  eval "$(fn stop_for_rollback)"
  eval "$(fn start_after_rollback)"
  eval "$(fn cmd_rollback)"
  cmd_rollback
)
if out=$(run_rollback_same_schema 2>&1); then
  calls=$(cat "$tmp/c4-rollback-same.calls")
  if [[ $calls == *"systemctl start podium-litestream.service"* && $calls == *"systemctl start podium-backup.timer"* ]]; then
    pass "schema-unchanged rollback starts Litestream and podium-backup.timer"
  else
    fail "schema-unchanged rollback missed backups: $calls"
  fi
else
  fail "schema-unchanged rollback harness failed: $out"
fi

# Rollback safety: restore_previous_files must not start Litestream before
# podium-server, and podium-litestream.service must set UMask=0007.
if grep -q 'podium-litestream' <(fn restore_previous_files | grep -E 'systemctl\s+(start|restart)'); then
  fail "restore_previous_files starts or restarts podium-litestream before podium-server"
else
  pass "restore_previous_files does not start Litestream before podium-server"
fi
if grep -Eq '^UMask=0007$' deploy/systemd/podium-litestream.service; then
  pass "podium-litestream.service sets UMask=0007"
else
  fail "podium-litestream.service is missing UMask=0007"
fi

# v2.2.6 Stage A (A1, A2, V226-10): shared rollback helpers, db_group_rw exit code,
# db_group_rw_warn wrapper, and finish_upgrade resume failure on db_group_rw.
run_stop_for_rollback() (
  local calls="$tmp/a1-stop.calls"
  : > "$calls"
  systemctl() { printf '%s\n' "$*" >> "$calls"; return 0; }
  eval "$(fn stop_for_rollback)"
  stop_for_rollback
  cat "$calls"
)
if out=$(run_stop_for_rollback 2>&1) && [[ $out == *"stop podium-litestream.service podium-server.service"* ]]; then
  pass "stop_for_rollback stops Litestream and the server"
else
  fail "stop_for_rollback did not stop Litestream and the server: $out"
fi

run_start_after_rollback() ( # LITESTREAM_RC
  local calls="$tmp/a1-start-$1.calls" ls_rc=$1
  : > "$calls"
  systemctl() { printf '%s\n' "$*" >> "$calls"; return 0; }
  wait_healthz() { printf 'wait_healthz\n' >> "$calls"; return 0; }
  litestream_configured() { return "$ls_rc"; }
  die() { printf '%s\n' "$*"; exit 1; }
  eval "$(fn start_after_rollback)"
  start_after_rollback
  cat "$calls"
)
if out=$(run_start_after_rollback 1 2>&1) && [[ $out != *"start podium-litestream.service"* && $out == *"start podium-backup.timer"* ]]; then
  pass "start_after_rollback skips Litestream when unconfigured"
else
  fail "start_after_rollback with litestream_configured false: $out"
fi
if out=$(run_start_after_rollback 0 2>&1); then
  judge_line=$(grep -nF 'start podium-judge.service' <<<"$out" | head -n1 | cut -d: -f1 || true)
  ls_line=$(grep -nF 'start podium-litestream.service' <<<"$out" | head -n1 | cut -d: -f1 || true)
  if [[ -n $judge_line && -n $ls_line && $ls_line -gt $judge_line ]]; then
    pass "start_after_rollback starts Litestream after the judge when configured"
  else
    fail "start_after_rollback order when configured: $out"
  fi
else
  fail "start_after_rollback with litestream_configured true failed: $out"
fi

run_db_group_rw_fail() ( # FN_NAME
  local dbdir="$tmp/a2-db" fakebin="$tmp/a2-bin"
  mkdir -p "$dbdir" "$fakebin"
  : > "$dbdir/podium.db"
  printf '#!/bin/sh\nexit 1\n' > "$fakebin/chmod"
  chmod +x "$fakebin/chmod"
  db_path() { echo "$dbdir/podium.db"; }
  setpriv() {
    while [[ $1 != -- ]]; do shift; done
    shift
    PATH="$fakebin:$PATH" "$@"
  }
  eval "$(fn db_group_rw)"
  eval "$(fn db_group_rw_warn)"
  "$1"
)
if out=$(run_db_group_rw_fail db_group_rw 2>&1); then
  fail "db_group_rw returned 0 when chmod failed"
else
  pass "db_group_rw returns non-zero when chmod fails"
fi
if out=$(run_db_group_rw_fail db_group_rw_warn 2>&1) && [[ $out == *"warning: could not make "*" group-writable for Litestream"* ]]; then
  pass "db_group_rw_warn prints a warning and returns 0 when chmod fails"
else
  fail "db_group_rw_warn on failed chmod: $out"
fi

run_finish_upgrade_db_perm_fail() (
  log() { :; }
  systemctl() { return 0; }
  wait_healthz() { return 0; }
  db_group_rw() { echo "chmod failed"; return 1; }
  stop_failed_finish() { :; }
  upgrade_recovery_message() { printf '%s\n' "$1"; }
  eval "$(fn finish_upgrade)"
  finish_upgrade "$tmp/bak" test-release resume
)
if out=$(run_finish_upgrade_db_perm_fail 2>&1); then
  fail "finish_upgrade resume returned 0 when db_group_rw failed"
else
  code=$?
  if [[ $code == 2 && $out == *"Could not set the database permissions for Litestream."* ]]; then
    pass "finish_upgrade resume returns 2 and prints the permissions error when db_group_rw fails"
  else
    fail "finish_upgrade resume db_group_rw failure returned $code: $out"
  fi
fi

# J14: Caddyfile sets server timeouts (with no write timeout for SSE) and
# scopes the 33 MB body limit to pack uploads instead of every route.
caddyfile="$here/../deploy/Caddyfile"
if grep -q 'read_header 10s' "$caddyfile" && grep -q 'read_body 2m' "$caddyfile" && grep -q 'idle 2m' "$caddyfile" && ! grep -Eq '^[[:space:]]*write[[:space:]]' "$caddyfile"; then
  pass "Caddyfile sets read_header, read_body and idle timeouts with no write timeout"
else
  fail "Caddyfile timeouts block is missing or sets a write timeout"
fi
if grep -q '@pack path /api/admin/problems/import /api/admin/problems/\*/tests' "$caddyfile" \
   && grep -q 'max_size 33MB' "$caddyfile" \
   && grep -q 'max_size 5MB' "$caddyfile" \
   && grep -q 'max_size 1MB' "$caddyfile"; then
  pass "Caddyfile scopes 33MB to packs, 5MB to AI review and 1MB to other routes"
else
  fail "Caddyfile request_body limits are missing"
fi
if fn cmd_upgrade | grep -q 'upgrade_caddyfile'; then
  pass "cmd_upgrade applies the release Caddyfile"
else
  fail "cmd_upgrade does not call upgrade_caddyfile"
fi
if command -v caddy >/dev/null; then
  sed 's/PODIUM_HOST/example.com/g' "$caddyfile" > "$tmp/Caddyfile"
  if out=$(caddy validate --config "$tmp/Caddyfile" --adapter caddyfile 2>&1); then
    pass "caddy validate accepts deploy/Caddyfile"
  else
    fail "caddy validate rejected deploy/Caddyfile: $out"
  fi
else
  echo "skip: caddy not installed, caddy validate not run"
fi

# J3: isolate_tuning disables io_uring, cmd_upgrade applies it, and cmd_verify
# prints both kernel.io_uring_disabled and apparmor_restrict_unprivileged_userns.
if fn isolate_tuning | grep -q 'kernel.io_uring_disabled = 2'; then
  pass "isolate_tuning sets kernel.io_uring_disabled = 2"
else
  fail "isolate_tuning does not set kernel.io_uring_disabled = 2"
fi
if fn cmd_upgrade | grep -q 'isolate_tuning'; then
  pass "cmd_upgrade applies isolate_tuning"
else
  fail "cmd_upgrade does not call isolate_tuning"
fi
if fn cmd_verify | grep -q 'kernel.io_uring_disabled' && fn cmd_verify | grep -q 'kernel.apparmor_restrict_unprivileged_userns'; then
  pass "cmd_verify reports kernel.io_uring_disabled and apparmor_restrict_unprivileged_userns"
else
  fail "cmd_verify does not check io_uring_disabled and apparmor_restrict_unprivileged_userns"
fi

if (( fails > 0 )); then echo "$fails install.sh check(s) failed"; exit 1; fi
echo "install.sh checks passed"
