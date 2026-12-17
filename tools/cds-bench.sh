#!/usr/bin/env bash
# Stage B Java CDS sandbox benchmark harness (B2 bytes, B3 single, B3 queued).
# Runs as root inside WSL2 or on Linux from the repository root.
#
#   sudo bash tools/cds-bench.sh bytes
#   sudo bash tools/cds-bench.sh single
#   sudo bash tools/cds-bench.sh queued
set -euo pipefail

mode=${1:-}
case "$mode" in
  bytes|single|queued) ;;
  *)
    echo "usage: sudo bash tools/cds-bench.sh <bytes|single|queued>" >&2
    exit 2
    ;;
esac

[[ $(id -u) -eq 0 ]] || { echo "cds-bench.sh: run as root" >&2; exit 1; }
id judge >/dev/null 2>&1 || { echo "cds-bench.sh: user judge missing" >&2; exit 1; }

here="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
bin="$here/server/bin"

prepare_corpus() {
  local dst=$1
  mkdir -p "$dst/problems" "$dst/tools/loadtest/corpus"
  cp -r "$here/problems/." "$dst/problems/"
  cp -r "$here/tools/loadtest/corpus/." "$dst/tools/loadtest/corpus/"
  chmod -R a+rX "$dst"
}

if [[ $mode == bytes || $mode == single ]]; then
  testbin="$bin/judge.test"
  [[ -f $testbin ]] || { echo "cds-bench.sh: missing $testbin (cross-compile with go test -c -tags sandbox -o server/bin/judge.test ./internal/judge)" >&2; exit 1; }
  work=$(mktemp -d /tmp/podium-cds-corpus.XXXXXX)
  chmod 755 "$work"
  trap 'rm -rf "$work"' EXIT
  prepare_corpus "$work"
  if [[ $mode == bytes ]]; then
    bash "$here/tools/sandbox-test.sh" "$testbin" -test.v -test.timeout 10m -test.run '^TestJavaCDSBytes$' -repo "$work"
  else
    bash "$here/tools/sandbox-test.sh" "$testbin" -test.v -test.timeout 15m -test.run '^TestJavaCDSSingle$' -repo "$work"
  fi
  exit 0
fi

# mode == queued: one podium-server on a temp state dir, podium-judge started
# and stopped once per arm (off, then on), 5 batches of 4 concurrent Java Run
# requests per arm (20 jobs per arm), measuring lock_wait_ms + compile_wall_ms.
[[ -f $bin/podium-server && -f $bin/podium-judge ]] || {
  echo "cds-bench.sh: missing $bin/podium-server or $bin/podium-judge" >&2
  exit 1
}

server_user=podium
id "$server_user" >/dev/null 2>&1 || server_user=root
state=$(mktemp -d /tmp/podium-cds-queued.XXXXXX)
server_pid=
judge_pid=
cleanup() {
  [[ -n $judge_pid ]] && kill "$judge_pid" 2>/dev/null || true
  [[ -n $server_pid ]] && kill "$server_pid" 2>/dev/null || true
  wait 2>/dev/null || true
  rm -rf "$state"
}
trap cleanup EXIT INT TERM

listen="127.0.0.1:18090"
judge_listen="127.0.0.1:18091"
base_url="http://$listen"

install -d -m 755 "$state"
chmod 755 "$state"
install -d -m 700 -o "$server_user" "$state/server"
install -d -m 700 -o judge "$state/judge"
install -m 755 "$bin/podium-server" "$state/podium-server"
install -m 755 "$bin/podium-judge" "$state/podium-judge"

runuser -u "$server_user" -- env -i PATH=/usr/bin:/bin PODIUM_MODE=testing \
  PODIUM_BASE_URL="$base_url" PODIUM_LISTEN="$listen" PODIUM_JUDGE_LISTEN="$judge_listen" \
  PODIUM_LOG_LEVEL=info PODIUM_DB_PATH="$state/server/podium.db" \
  PODIUM_TESTS_DIR="$state/server/tests" \
  "$state/podium-server" >"$state/server.log" 2>&1 &
server_pid=$!

for _ in $(seq 1 40); do
  if curl -sf "$base_url/healthz" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
curl -sf "$base_url/healthz" >/dev/null || { echo "cds-bench.sh: server failed to start"; cat "$state/server.log"; exit 1; }

run_arm() {
  local arm=$1
  local log="$state/judge-$arm.log"
  rm -rf "$state/judge/cache"
  install -d -m 700 -o judge "$state/judge/cache"
  runuser -u judge -- env -i PATH=/usr/bin:/bin PODIUM_MODE=testing \
    PODIUM_SERVER_URL="http://$judge_listen" PODIUM_LOG_LEVEL=info \
    PODIUM_JUDGE_CACHE_DIR="$state/judge/cache" PODIUM_JUDGE_LANES=2 \
    PODIUM_JUDGE_MEMORY_BUDGET_MB=1024 PODIUM_JUDGE_ASYNC_REPORTS=off \
    PODIUM_JUDGE_PCH=off PODIUM_JUDGE_JAVA_CDS="$arm" \
    "$state/podium-judge" work >"$log" 2>&1 &
  judge_pid=$!

  local expect="Java CDS $arm"
  local ready=0
  for _ in $(seq 1 40); do
    if grep -q "$expect" "$log" 2>/dev/null; then ready=1; break; fi
    sleep 0.25
  done
  if (( ready == 0 )); then
    echo "cds-bench.sh: judge did not log '$expect'" >&2
    cat "$log" >&2
    exit 1
  fi

  python3 - "$base_url" "$here/problems/average-speed" "$log" "$arm" <<'PY'
import concurrent.futures, http.cookiejar, io, json, pathlib, sys, time, urllib.error, urllib.request, zipfile

base, pack_dir, log_path, arm = sys.argv[1], pathlib.Path(sys.argv[2]), pathlib.Path(sys.argv[3]), sys.argv[4]

def make_client(email):
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    def call(method, path, body=None, content_type="application/json"):
        data = None
        headers = {"Origin": base}
        if body is not None:
            data = body if isinstance(body, bytes) else json.dumps(body).encode()
            headers["Content-Type"] = content_type
        req = urllib.request.Request(base + path, data=data, method=method, headers=headers)
        with opener.open(req, timeout=60) as resp:
            raw = resp.read()
            return resp.status, (json.loads(raw) if raw else None)
    code, _ = call("POST", "/api/auth/test-signin", {"email": email, "role": "owner", "next": "/"})
    assert code == 200, f"signin {email} {code}"
    return call

call = make_client("cds-bench-0@podium.test")
code, listed = call("GET", "/api/admin/problems")
assert code == 200
pid = None
for p in listed.get("problems", []):
    if p["slug"] == "average-speed":
        pid = p["id"]
if pid is None:
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w", zipfile.ZIP_DEFLATED) as z:
        for f in sorted(pack_dir.rglob("*")):
            if f.is_file():
                z.write(f, f.relative_to(pack_dir).as_posix())
    code, created = call("POST", "/api/admin/problems/import", buf.getvalue(), "application/zip")
    assert code == 201, f"import {code} {created}"
    pid = created["id"]

src = (pack_dir / "solution.java").read_text(encoding="utf-8")

def read_timings():
    rows = []
    if not log_path.exists():
        return rows
    for line in log_path.read_text(encoding="utf-8", errors="replace").splitlines():
        try:
            m = json.loads(line)
        except Exception:
            continue
        if m.get("msg") == "job timing" and m.get("language") == "java21":
            rows.append(m)
    return rows

clients = [call] + [make_client(f"cds-bench-{i}@podium.test") for i in range(1, 4)]
expected = 0
for batch in range(5):
    def fire(idx):
        code_body = src + f"\n// arm={arm} batch={batch} job={idx}\n"
        for attempt in range(5):
            try:
                c, out = clients[idx]("POST", f"/api/workspace/{pid}/run", {
                    "language": "java21",
                    "source": code_body,
                    "input": "100 2\n",
                })
                assert c == 202, f"run {c} {out}"
                return out
            except urllib.error.HTTPError as e:
                if e.code == 429 and attempt < 4:
                    time.sleep(2.0)
                    continue
                raise
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as ex:
        list(ex.map(fire, range(4)))
    expected += 4
    deadline = time.time() + 90
    while len(read_timings()) < expected:
        if time.time() > deadline:
            raise SystemExit(f"arm {arm} batch {batch}: timed out waiting for {expected} job timing lines (got {len(read_timings())})")
        time.sleep(0.2)
    time.sleep(1.5)

rows = read_timings()
assert len(rows) == 20, f"expected 20 timing rows, got {len(rows)}"
for r in rows:
    assert r.get("compiles_cached", 0) == 0, f"unexpected cached compile: {r}"
totals = sorted(float(r["lock_wait_ms"]) + float(r["compile_wall_ms"]) for r in rows)
med = (totals[9] + totals[10]) / 2.0
p95 = totals[18]
print(f"CDS_QUEUED arm={arm} values_ms={[round(x, 2) for x in totals]}")
print(f"CDS_QUEUED arm={arm} median_ms={med:.2f} p95_ms={p95:.2f}")
PY

  kill "$judge_pid" 2>/dev/null || true
  wait "$judge_pid" 2>/dev/null || true
  judge_pid=
}

run_arm off
run_arm on
