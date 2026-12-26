#!/usr/bin/env bash
# pi's turn end is hw's (setup/briefs/pi-vendor-v1.md, piece 3). The adapter's
# `agent_before_settle` runs `hw executor-turn-end --hook-json` as vendor pi and,
# when hw answers {"decision":"block"} — a handback refused, or a queued ruling
# claimed — returns it as one custom_message plus `continue: true`: the pi form of
# Claude's Stop-hook block. Driven with pi's own payload shapes against a stub hw.
# OLD: no adapter exists, so nothing runs at a pi turn end (measured live too:
# docs/pi-vendor.md, turn_state never published).
# As at dispatch, the Unix socket path must fit macOS' 103-byte limit.
export TMPDIR="$(cd -P /tmp && pwd)"
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

ADAPTER="${PI_ADAPTER_SOURCE:-$ROOT/setup/pi/hw-executor.ts}"
DRIVER="$ROOT/setup/pi/test-hw-executor.mjs"
command -v node >/dev/null 2>&1 || fail "node is required to drive the pi adapter"
[ -r "$ADAPTER" ] || fail "no pi adapter at $ADAPTER — nothing runs at a pi executor's turn end"

fake="$TMP/brain"; mkdir -p "$fake/bin"
cat > "$fake/bin/hw" <<'STUB'
#!/usr/bin/env bash
printf '%s|%s|%s\n' "$*" "${HW_EXECUTOR_VENDOR:-}" "${HW_TURN_HAD_INPUT:-}" >> "$STUB_LOG"
[ "${STUB_ALLOW:-0}" = 1 ] && exit 0
printf '{"decision":"block","reason":"STUB-REASON: report with done-invoker"}\n'
exit 8
STUB
chmod +x "$fake/bin/hw"
export STUB_LOG="$TMP/hw.log"; : > "$STUB_LOG"

out="$(HW_BRAIN_ROOT="$fake" HW_TASK=t HW_RUN=r HW_WORKDIR="$TMP" HW_PROJECT=setup \
  node --experimental-strip-types --no-warnings "$DRIVER" "$ADAPTER" turn-end 2>&1)" \
  || fail "the pi turn-end adapter did not behave: $out"
printf '%s\n' "$out" | while IFS= read -r l; do case "$l" in "ok - "*) pass "${l#ok - }" ;; esac; done
grep -q '^executor-turn-end --hook-json|pi|' "$STUB_LOG" \
  || fail "the adapter did not call hw executor-turn-end --hook-json as vendor pi: $(cat "$STUB_LOG")"
pass "the adapter asks hw (executor-turn-end --hook-json, HW_EXECUTOR_VENDOR=pi) — the predicate is hw's, not the extension's"

# Outside an hw executor the turn end is inert: no hw call at all.
: > "$STUB_LOG"
HW_BRAIN_ROOT="$fake" node --experimental-strip-types --no-warnings --input-type=module -e '
  const m = await import(process.argv[1]); const h = {};
  m.default({ on(n, f) { (h[n] ??= []).push(f); }, registerMcpServer() {} });
  if (h.agent_before_settle) { console.log("registered"); process.exit(1); }' "$ADAPTER" >/dev/null 2>&1 \
  || fail "the adapter registered a turn-end handler outside an hw executor"
[ ! -s "$STUB_LOG" ] || fail "hw was called outside an hw executor"
pass "outside an hw executor (no HW_TASK/HW_RUN/HW_WORKDIR) the adapter does not touch the turn end"

# Offline integration: real adapter and real Go turn-end/close guard. Only the terminal transport is fake.
export WORK="$TMP/work"
BIN="$TMP/bin"; mkdir -p "$BIN"; cp -RL "$ROOT/bin/." "$BIN/"
cat > "$BIN/hc" <<'STUB'
#!/bin/sh
case "$1" in
  get)
    if [ "$2" = pDev ]; then
      printf '{"address":"pDev","state":"live","labels":{"hw_role":"dev"}}\n'; exit 0
    fi
    status=idle
    case "$HW_TASK" in
      *-wait)
        n=$(cat "$PI_CLOSED.polls" 2>/dev/null || echo 0)
        printf '%s\n' "$((n + 1))" > "$PI_CLOSED.polls"
        [ "$n" -ge 2 ] || status=working ;;
    esac
    printf '{"address":"pIU","state":"live","status":{"state":"%s","app":"pi"}}\n' "$status" ;;
  ls)
    if [ -e "$PI_CLOSED" ]; then printf '{"terminals":[]}\n'; exit 0; fi
    case "$HW_TASK" in
      *-at-list)
        if [ ! -e "$PI_CLOSED.listing" ]; then
          touch "$PI_CLOSED.listing"
          n=0
          until [ -e "$PI_CLOSED.listing-ready" ]; do
            [ "$n" -lt 100 ] || exit 1
            n=$((n + 1)); sleep 0.05
          done
          case "$HW_TASK" in
            *sidecar-at-list) printf '{"terminals":[{"address":"pDev"},{"address":"pIU"}]}\n'; exit 0 ;;
            *wrong-at-list) printf '{"terminals":[{"address":"pOTHER"}]}\n'; exit 0 ;;
            *multiple-at-list) printf '{"terminals":[{"address":"pIU"},{"address":"pOTHER"}]}\n'; exit 0 ;;
            *empty*-at-list) printf '{"terminals":[]}\n'; exit 0 ;;
          esac
        else
          case "$HW_TASK" in
            *empty*-at-list) touch "$PI_CLOSED.confirmation" ;;
          esac
          case "$HW_TASK" in
            *empty-at-list) printf '{"terminals":[]}\n'; exit 0 ;;
            *empty-error-at-list) exit 1 ;;
          esac
        fi ;;
    esac
    printf '{"terminals":[{"address":"pIU"}]}\n' ;;
  kill) printf '%s\n' "$2" >> "$PI_CLOSED.kills"; touch "$PI_CLOSED" ;;
  rm) : ;;
  *) exit 1 ;;
esac
STUB
chmod +x "$BIN/hc"
export PATH="$BIN:$PATH"
failed=0
for scenario in own own-task2 own-wait later intervening queued draft unknown-ui unproved task-changed later-aborted late-draft late-draft-wait draft-at-recheck no-probe own-at-list own-sidecar-at-list draft-at-list abort-at-list wrong-at-list multiple-at-list empty-at-list empty-then-live-at-list empty-error-at-list; do
  task="pi-proof-$scenario"
  run=20261130-120000-123
  wd="$WORK/setup/$task"
  state="$wd/.hw/$run"
  run_tmp="$TMP/hw-run-tmp/$run"
  mkdir -p "$state" "$run_tmp"
  printf "HW_LAUNCH_MODE='tab'\nTMPDIR='%s'\n" "$run_tmp" > "$state/env"
  printf '{"key":"pane","value":"pIU"}\n{"key":"session_vendor","value":"pi"}\n' > "$state/receipt.jsonl"
  printf 'setup %s pIU\n' "$task" > "$state/hc"
  TMPDIR="$run_tmp" HW_DONE_TURN_POLL=0.1 PI_CLOSED="$state/closed-by-guard" HW_TASK="$task" HW_RUN="$run" HW_WORKDIR="$wd" HW_PROJECT=setup HW_BRAIN_ROOT="$TMP" \
    node --experimental-strip-types --no-warnings "$DRIVER" "$ADAPTER" report-turn || failed=1
done
[ "$failed" = 0 ] || fail 'offline Pi/hc close guard regression'
