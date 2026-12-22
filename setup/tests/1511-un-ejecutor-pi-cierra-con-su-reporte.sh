#!/usr/bin/env bash
# gate-when: ^(setup/(pi/(hw-executor|hw-brainer)\.ts|pi/test-report-close\.mjs|e2e-cheap-executors|tests/1511-[^/]*\.sh)|core/(channel_send(_hc|_pi|_settle)?|wrappers_stall_watch|t3_stall|t3_outbox|t3_turnend|t3_ruling|t3_lifecycle_[^/]+|t4_done(_guard)?|t4_hc|t4_revive(_hc)?)\.go|core/(internal/lifecycle/[^/]+|invokers/(done|done_flush|done_lifecycle|state|route|close))\.go)$
# A pi executor closes with its report the way a claude one does (setup/briefs/pi-claude-close-parity.md). Two REAL pi sessions, offline
# (setup/pi/test-report-close.mjs), with the real done-invoker, channel-send, hw ruling, outbox flush and hw done. HC transport is stubbed.
# RC_OLD_ROOT=<base tree>, HW_CORE and RC_INVOKERS=<same tree's binaries> drive the same assertions against OLD.
# An absent adapter, a consumed blocked report, a failed write and an interrupted close hand-off are not settlement.
export TMPDIR="$(cd -P /tmp && pwd)" # a Unix socket path fits macOS' 103 bytes
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

SRC="${RC_OLD_ROOT:-$ROOT}"
DRIVER="$ROOT/setup/pi/test-report-close.mjs"
command -v node >/dev/null 2>&1 || fail "1511: node is required to drive pi"
PWH="$(python3 -I -c 'import os, pwd; print(pwd.getpwuid(os.getuid()).pw_dir)')"
PI_BIN="$(command -v pi 2>/dev/null || true)"; [ -n "$PI_BIN" ] || PI_BIN="$PWH/.npm-global/bin/pi"
if [ ! -x "$PI_BIN" ]; then pass "1511 skipped (no pi on this machine)"; exit 0; fi
if [ -z "${RC_INVOKERS:-}" ]; then need_invokers; RC_INVOKERS="$HW_INVOKERS"; fi

# macOS scans every new executable file once, one at a time machine-wide (4-9 s each under load, no CPU of ours). The
# cases hardlink one read-only copy, so each tool is scanned once and not once per case.
mkdir -p "$TMP/tools" && cp -R "$SRC/bin/." "$TMP/tools/" && find "$TMP/tools" -type f -exec chmod a-w {} +
# Nothing a case started outlives the subject, red or cut too: its brainer, and an `hc serve` a tool opened in the case's HOME.
end_cases() {
  local p
  for p in $(ps -axEwwo pid=,command= 2>/dev/null | awk -v h="HOME=$TMP/[0-9]+/home" '$0 ~ h { print $1 }'); do kill -9 "$p" 2>/dev/null || true; done
}
trap end_cases EXIT

one() {  # <scenario> <short slot for the socket path>
  local s="$1" d="$TMP/$2" run=20261216-120000-101 task="pi-close-$1"
  local wd="$d/work/setup/$task" core_for="$HW_CORE" invokers_for="$RC_INVOKERS"
  if [[ "$s" == owned* && -n "${fixture_bin:-}" ]]; then
    core_for="$fixture_bin/hwcore"; invokers_for="$fixture_bin/invokers"
  fi
  mkdir -p "$d/brain/setup" "$d/bin" "$d/home" "$wd/.hw/$run/artifacts" "$d/hw-run-tmp/$run" "$d/agent-executor" "$d/agent-brainer"
  cp -Rl "$TMP/tools/." "$d/bin/"
  # The detached cockpit writer can outlive a successful fixture close and
  # reach real HC after teardown removes the stub. No rendering is under test.
  mv "$d/bin/cockpit-state" "$d/bin/cockpit-state.real"
  printf '#!/usr/bin/env bash\n[ "$1" != --kick ] || exit 0\nexec "$0.real" "$@"\n' > "$d/bin/cockpit-state"
  chmod +x "$d/bin/cockpit-state"
  if [ "$s" = stallLivePi ]; then
    mv "$d/bin/stall-watch" "$d/bin/stall-watch.real"
    printf '#!/usr/bin/env bash\nexport RC_STALL_PROBE=1\nexec %q "$@"\n' "$d/bin/stall-watch.real" > "$d/bin/stall-watch"
    chmod +x "$d/bin/stall-watch"
  fi
  mkdir -p "$d/setup"; ln -s "$SRC/setup/guards" "$d/setup/guards"; ln -s "$SRC/core" "$d/core"
  cp "$SRC/projects.json" "$SRC/guards.json" "$d/"
  cat > "$d/bin/hc" <<STUB
#!/usr/bin/env bash
R="$d"
rec() {
  local pid fg app; app="\$(cat "\$R/\$1.app" 2>/dev/null || echo pi)"; pid="\$(cat "\$R/\$1.pid" 2>/dev/null)"; fg="\$(cat "\$R/\$1.fg" 2>/dev/null || echo "\$pid")"
  printf '{"address":"%s","state":"live","pid":%s,"cwd":"%s","argv":["%s"],"foreground":{"pid":%s,"argv":["%s"]},"turn":%s,"status":{"app":"%s","state":"%s"},"labels":{%s}}\n' \
    "\$1" "\${pid:-0}" "\$2" "\$app" "\${fg:-0}" "\$app" "\$(cat "\$R/\$1.turn" 2>/dev/null || echo 1)" "\$app" "\$(cat "\$R/\$1.state" 2>/dev/null || echo idle)" "\$3"
}
case "\$1" in
  get)
    if [ "\${RC_STALL_PROBE:-}" = 1 ] && [ "\$2" = t2 ]; then
      cat "\$R/t2.state" >> "\$R/stall-probes"; printf '\\n' >> "\$R/stall-probes"
    fi
    if [ "\$2" = t1 ] && [ -f "\$R/fail-second-get" ] && [ ! -f "\$R/failed-second-get" ]; then
      if [ -f "\$R/passed-first-get" ]; then touch "\$R/failed-second-get"; exit 1; fi
      touch "\$R/passed-first-get"
    fi
    case "\$2" in
      t1) [ -s "\$R/t1.pid" ] || { printf '{"address":"t1","state":"finished"}\n'; exit 0; } ;;
      t2) [ ! -e "\$R/t2.killed" ] || { printf '{"address":"t2","state":"finished"}\n'; exit 0; } ;;
    esac
    case "\$2" in
      t1) rec t1 "$d/brain/setup" '"label":"brain"' ;;
      t2) rec t2 "$wd" '"hw_project":"setup","hw_task":"$task","hw_run":"$run","hw_invoker":"t1"' ;;
      *) exit 1 ;;
    esac | python3 -I -c 'import json, sys
doc = json.load(sys.stdin)
try: kept = open(sys.argv[1]).read().splitlines()
except OSError: kept = []
for k, v in map(json.loads, kept):
    doc["labels"][k] = v
doc["labels"] = {k: v for k, v in doc["labels"].items() if v}
print(json.dumps(doc))' "\$R/\$2.labels" ;;
  ls) if [ -e "\$R/t2.killed" ]; then printf '{"terminals":[]}\n'; else printf '{"terminals":[{"address":"t2","cwd":"%s"}]}\n' "$wd"; fi ;;
  send) shift; [ "\$1" != -- ] || shift
    python3 -I -c 'import json, sys; print(json.dumps("<hc from=\"t9 x\">" + sys.argv[1] + "</hc>"))' "\$2" >> "\$R/\$1.typed" ;;
  kill)
    touch "\$R/\$2.killed"
    if [ '$s' = ownedPID ] && [ "\$2" = t2 ]; then kill -TERM "\$(cat "\$R/t2.pid")"; fi ;;
  label) t="\$2"; shift 2; python3 -I -c 'import json, sys
for kv in sys.argv[1:]:
    k, _, v = kv.partition("="); print(json.dumps([k, v]))' "\$@" >> "\$R/\$t.labels" ;;
  wait|rm) : ;;
  *) exit 1 ;;
esac
STUB
  chmod +x "$d/bin/hc"
  printf "HW_LAUNCH_MODE='tab'\nHW_WORKDIR='%s'\nHW_RUN='%s'\nHW_INVOKER_PANE='t1'\nTMPDIR='%s'\n" "$wd" "$run" "$d/hw-run-tmp/$run" > "$wd/.hw/$run/env"
  printf '{"key":"pane","value":"t2"}\n{"key":"session_vendor","value":"pi"}\n' > "$wd/.hw/$run/receipt.jsonl"
  printf 'setup %s t2\n' "$task" > "$wd/.hw/$run/hc"
  local proof=3000 grace=0 close_wait=5000
  case "$s" in closeChildDies|protectedCloseIsFinal|ownedCloseCrash|ownedRefusal) close_wait=300 ;; esac
  [ "$s" != late ] && [ "$s" != rulingBeatsFlush ] || proof=1000
  [ "$s" != laterInput ] && [ "$s" != rulingLater ] || grace=5
  (cd "$wd" && env -u HERDR_PANE_ID -u HERDR_ENV -u HERDR_SOCKET_PATH -u HW_CHAINING_ENABLED -u HW_DONE_KEEP_PANE -u HW_PI_PROFILE -u PI_SUBAGENT_CHILD \
    HW_CORE="$core_for" HW_INVOKERS="$invokers_for" PATH="$d/bin:$PATH" HOME="$d/home" TMPDIR="$d/hw-run-tmp/$run" HW_LOCK_DIR="$d" WORK="$d/work" HW_BRAIN_ROOT="$d" HW_PROJECTS_JSON="$d/projects.json" \
    PI_TEST_CLI="$PI_BIN" RC_ROOT="$d" RC_ADAPTERS="$SRC/setup/pi" HC_TERMINAL_ID=t2 HW_PROJECT=setup HW_TASK="$task" HW_RUN="$run" HW_WORKDIR="$wd" \
    HW_INVOKER_PANE=t1 HW_ARTIFACTS="$wd/.hw/$run/artifacts" HW_EXECUTOR_VENDOR=pi ENGRAM_PORT=9 HW_HC_PROOF_MS="$proof" HW_CLOSE_GRACE_SECONDS="$grace" \
    HW_QUEUED_FLUSH_EVERY_S=1 HW_FLUSH_CLOSE_WAIT_MS="$close_wait" HW_DONE_TURN_POLL=0.1 HW_INVOKER_WAIT_MS=20000 \
    timeout 240 node --experimental-strip-types --no-warnings "$DRIVER" "$s") > "$TMP/$s.out" 2>&1
}
# Exact OLD/NEW selected runs supply both executables. The ordinary subject
# builds a separate cohort for its new cases; installed binaries stay inactive.
fixture_bin=""
if [ -z "${RC_SCENARIOS:-}" ]; then
  fixture_bin="$TMP/owned-bin"
  mkdir -p "$fixture_bin"
  gocache_seed_mutants "$TMP/gocache-fixture"
  (cd "$SRC/core" && env GOCACHE="$MUT_GOCACHE" GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOWORK=off go build -tags hw_lifecycle_fixture -o "$fixture_bin/" . ./cmd/invokers)
fi
scenarios="${RC_SCENARIOS:-backgroundWake stallLivePi executorReceipt executorReceiptLate executorReceiptHoldAtBoundary executorReceiptLateReplaced executorReceiptLateReused executorReceiptDuringSettle executorReceiptMiss executorReceiptDropThenClose executorReceiptFresh busy socketSwept brainerDirectorySwept claudeSender ruling rulingLater rulingQueued continued silent late senderDies reportWhileRulingInFlight reportWhileUncertainRulingInFlight rulingBeatsFlush settlementWriteFails flusherDies closeChildDies closeChildDiesEarly protectedCloseIsFinal staleGeneration brainerDies laterInput recoveredLaterInput recoveredDraft queuedInput noAdapter identityLookupFails ownedOrders ownedPrepared ownedMixed ownedPublicationFails ownedNoAdapter ownedUtf8 ownedPID ownedCloseCrash ownedRefusal}"
pids=()
i=0
for s in $scenarios; do
  # Each case starts two Pi sessions and real shell/Go children. Bound contention on the proof windows.
  if [ "${#pids[@]}" -ge 8 ]; then wait "${pids[0]}" || :; pids=("${pids[@]:1}"); fi
  i=$((i + 1))
  one "$s" "$i" & pids+=("$!")
done
for p in "${pids[@]}"; do wait "$p" || :; done
red=0
for s in $scenarios; do
  if grep -q "^ok - $s$" "$TMP/$s.out"; then
    if [ "$s" = ownedPID ]; then grep '^observed guarded close:' "$TMP/$s.out"; fi
    pass "1511 $s"
  else
    red=1; printf 'not ok - 1511 %s\n' "$s"; tail -40 "$TMP/$s.out"
  fi
done
[ "$red" = 0 ] || fail "1511: a pi executor did not close (or closed) against its report"
