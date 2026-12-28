#!/usr/bin/env bash
# A send the receiver had not confirmed (channel-send exit 5) is followed up: the sender is told ONCE whether it landed.
# gate-when: ^(core/(channel_send[^/]*|t3_outbox|t3_holdwitness)\.go|bin/claude-delivery-receipt\.py|setup/tests/1508-[^/]*\.sh)$
# cache: never — it runs the real hw-core shim against a fake `hc`, with a detached process
#
# THE CASE (2026-12-13): an ask sent to a brainer mid-/compact was written into its transcript 16 s later; channel-send
# looked in the first 3 s, then only at counters that stay still, and said exit 5. Nobody ever told the executor.
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

command -v go >/dev/null 2>&1 || { pass "1508: skipped — no go toolchain, so there is no hw-core to run"; exit 0; }
export GOCACHE="${GOCACHE:-$HW_GOCACHE_DEFAULT}" GOPATH="$TMP/gopath" CGO_ENABLED=0 GOTOOLCHAIN=local
CONTRACT_ROOT="$ROOT"; . "$ROOT/setup/tests/contract-hw/world.sh"
CORE="${CS1508_CORE:-$(contract_core_bin "$TMP/core")}"  # CS1508_CORE: a hw-core built from another tree (OLD/NEW); an HW_ name is scrubbed by _common.sh || fail "1508: hw-core did not build"
[ -x "$CORE" ] || fail "1508: no hw-core to run"

SID=11111111-2222-3333-4444-555555555555
H="$TMP/home"; HWB="$TMP/hwb"; SENT="$TMP/sent"
mkdir -p "$HWB" "$TMP/cwd" "$H/.claude/sessions" "$H/.claude/projects/p" "$TMP/root/setup" "$TMP/root/bin"
printf '{"work":"%s","lanes":{"setup":{"space":"fixture","checkout_var":"FIXTURE_CHECKOUT"}}}\n' "$TMP/root" > "$TMP/root/projects.json"
# The detached settler infers its brainer root from the directory of its bin.
cp -L "$ROOT/bin/channel-send" "$ROOT/bin/hw" "$ROOT/bin/claude-delivery-receipt.py" "$TMP/root/bin/"
printf '{"pid":222,"sessionId":"%s","cwd":"%s"}' "$SID" "$TMP/cwd" > "$H/.claude/sessions/222.json"
TR="$H/.claude/projects/p/$SID.jsonl"

# tB is the receiver (a claude mid-turn: its counters never move), t7 the sender
cat > "$HWB/hc" <<'SH'
#!/bin/sh
case "$1" in
  get)
    if [ "$2" = tB ]; then pid=222; s=working; else pid=333; s="${SENDER_STATE:-idle}"; fi
    printf '{"address":"%s","state":"live","pid":%s,"cwd":"%s","turn":1,"status":{"app":"claude-code","state":"%s"},"labels":{}}\n' "$2" "$pid" "$CWD" "$s" ;;
  send)
    printf '%s %s\n' "$3" "$4" >> "$SENT"
    if [ -n "${LAND_AFTER:-}" ] && [ "$3" = tB ]; then
      (sleep "$LAND_AFTER"; printf '{"type":"user","message":{"content":"%s"}}\n' "$4" >> "$TR") >/dev/null 2>&1 &
    fi ;;
esac
exit 0
SH
printf '#!/bin/sh\necho "$*" >> "$SENT.herdr"\necho "{}"\n' > "$HWB/herdr"
chmod +x "$HWB/hc" "$HWB/herdr"

reset() { : > "$SENT"; printf '{"type":"user","message":{"content":"something else"}}\n' > "$TR"; }
cs() { # <env…> -- <message>: fills $TMP/err, rc in $RC
  local envs=(); while [ "$1" != -- ]; do envs+=("$1"); shift; done; shift
  RC=0
  env -i PATH="$HWB:/usr/bin:/bin" HOME="$H" TMPDIR="$TMP" HW_CORE="$CORE" CWD="$TMP/cwd" SENT="$SENT" TR="$TR" WORK="$TMP/root" \
    HC_TERMINAL_ID=t7 HW_HC_PROOF_MS=300 HW_HC_LAND_MS=100 HW_SETTLE_POLL_MS=100 HW_LEDGER_DIR="$TMP/ledger" ${envs[@]+"${envs[@]}"} \
    "$TMP/root/bin/channel-send" --report hc tB - "$1" > "$TMP/out" 2> "$TMP/err" || RC=$?
}
notices() { rg -c '^t7 \[delivery-settler\]' "$SENT" 2>/dev/null || echo 0; }
await() { local i; for i in $(seq 1 150); do eval "$1" && return 0; sleep 0.1; done; return 1; }

# A. the receiver ingests late
reset
cs HW_SETTLE_BOUND_S=30 -- "Envelope: run-a:ask:1. which table?"
[ "$RC" = 5 ] || fail "1508 late: exit $RC, want 5: $(cat "$TMP/err")"
[ "$(notices)" = 0 ] || fail "1508 late: the sender was told before anything landed: $(cat "$SENT")"
printf '{"type":"user","message":{"content":"Envelope: run-a:ask:1. which table?"}}\n' >> "$TR"
await '[ "$(notices)" = 1 ]' || fail "1508 late: the payload landed and the sender was never told: $(cat "$SENT") / $(cat "$TMP/err")"
rg -q '^t7 \[delivery-settler\] envelope run-a:ask:1 to tB: landed at [0-9]{2}:[0-9]{2}\.$' "$SENT" || fail "1508 late: the notice: $(cat "$SENT")"
sleep 1
[ "$(notices)" = 1 ] && [ "$(rg -c '^tB ' "$SENT")" = 1 ] || fail "1508 late: told or sent more than once: $(cat "$SENT")"
pass "1508: exit 5, the payload lands later, the sender is told once: landed at HH:MM"

# B. it never lands
reset
cs HW_SETTLE_BOUND_S=1 -- "Envelope: run-b:ask:1. which table?"
[ "$RC" = 5 ] || fail "1508 never: exit $RC: $(cat "$TMP/err")"
await '[ "$(notices)" = 1 ]' || fail "1508 never: the bound passed and the sender was not told: $(cat "$SENT")"
rg -q '^t7 \[delivery-settler\] envelope run-b:ask:1 to tB: NOT landed after 1 s' "$SENT" || fail "1508 never: the notice: $(cat "$SENT")"
pass "1508: a payload that never lands is said so when the bound passes"

# C. the incident: it lands inside the proof window, after the first transcript look, and no counter moves
reset
cs LAND_AFTER=0.6 HW_HC_PROOF_MS=2000 HW_SETTLE_BOUND_S=1 -- "Envelope: run-c:ask:1. which table?"
[ "$RC" = 0 ] || fail "1508 window: exit $RC, want 0 (the payload was in the transcript before the verdict): $(cat "$TMP/err")"
pass "1508: a payload that lands before the proof window closes is exit 0, not 5"

# D. the outbox entry an exit 5 left uncertain is settled by the same verdict
entry() { # <name>: what done-invoker writes after exit 5 (a blocked report: its pane is never closed)
  RD="$TMP/root/setup/$1/.hw/run-d"; mkdir -p "$RD/outbox"
  printf 'envelope=run-d\nproject=setup\ntask=%s\nrun=run-d\nstatus=blocked\nstate=uncertain\n' "$1" > "$RD/outbox/run-d.meta"
  printf 'Envelope: run-d. blocked\n' > "$RD/outbox/run-d.msg"
  : > "$RD/delivery-uncertain"
}
flush() { # <pane>: the brainer's own flush, as `brain <lane>` runs it
  env -i PATH="$HWB:/usr/bin:/bin" HOME="$H" TMPDIR="$TMP" HW_CORE="$CORE" CWD="$TMP/cwd" SENT="$SENT" TR="$TR" WORK="$TMP/root" \
    HC_TERMINAL_ID=t7 HW_HC_PROOF_MS=300 HW_HC_LAND_MS=100 HW_BRAIN_ROOT="$TMP/root" HW_LEDGER_DIR="$TMP/ledger" \
    "$TMP/root/bin/hw" outbox flush setup --to "$1" > "$TMP/flush.out" 2>&1 || true
}
reset; entry late
cs HW_SETTLE_BOUND_S=1 HW_SETTLE_META="$RD/outbox/run-d.meta" -- "Envelope: run-d. blocked"
await '[ "$(notices)" = 1 ]' || fail "1508 outbox: past the bound the sender was not told: $(cat "$SENT")"
for i in $(seq 1 50); do rg -q "^state=pending$" "$RD/outbox/run-d.meta" && break; sleep 0.1; done   # the settler tells, THEN settles the entry
# THE BLOCKER (review 32dc529 B1): the payload lands AFTER the bound; the next flush must read the transcript, not resend
printf '{"type":"user","message":{"content":"Envelope: run-d. blocked"}}\n' >> "$TR"
flush tB
[ "$(rg -c '^tB ' "$SENT")" = 1 ] || fail "1508 outbox: a report that landed after the bound was sent twice: $(cat "$SENT") / $(cat "$TMP/flush.out")"
[ ! -e "$RD/outbox/run-d.meta" ] || fail "1508 outbox: the late-landed report stayed in the outbox: $(cat "$TMP/flush.out")"
pass "1508: a report that lands after the bound is settled from the transcript, sent once"
# a receiver with no transcript to read (a herdr pane) is held for ever: never resent blind, however many flushes
rm -rf "$TMP/root/setup/late"; reset; entry herdr; : > "$SENT.herdr"
cs HW_SETTLE_BOUND_S=1 HW_SETTLE_META="$RD/outbox/run-d.meta" -- "Envelope: run-d. blocked"
await '[ "$(notices)" = 1 ]' || fail "1508 herdr: the sender was not told: $(cat "$SENT")"
for i in $(seq 1 50); do rg -q "^state=pending$" "$RD/outbox/run-d.meta" && break; sleep 0.1; done
: > "$SENT"; : > "$SENT.herdr"
flush w1:1; flush w1:1
[ ! -s "$SENT" ] && [ ! -s "$SENT.herdr" ] || fail "1508 herdr: an unconfirmed entry was resent without a transcript to check: $(cat "$SENT" "$SENT.herdr") / $(cat "$TMP/flush.out")"
rg -q "^state=uncertain$" "$RD/outbox/run-d.meta" || fail "1508 herdr: the entry left uncertain: $(cat "$RD/outbox/run-d.meta")"
pass "1508: an entry with no transcript to read is never resent blind"
rm -f "$TMP/root/setup/obligations.json" "$TMP/ledger/setup.jsonl"
rm -rf "$TMP/root/setup/herdr"; reset; entry landed   # (the uncertain one above is held by the same flush)
cs HW_SETTLE_BOUND_S=30 HW_WORKDIR="$TMP/root/setup/landed" HW_RUN=run-d -- "Envelope: run-d. blocked"
printf '{"type":"user","message":{"content":"Envelope: run-d. blocked"}}\n' >> "$TR"
await '[ ! -e "$RD/outbox/run-d.meta" ]' || fail "1508 outbox: a landed report stayed in the outbox: $(cat "$RD/outbox/run-d.meta") / $(tail -20 "$TMP"/hw-settle-*.out)"
[ ! -e "$RD/delivery-uncertain" ] || fail "1508 outbox: delivery-uncertain was left behind"
[ -f "$TMP/root/setup/obligations.json" ] && [ -f "$TMP/ledger/setup.jsonl" ] || fail "1508 outbox: detached report indexing escaped the fixture"
[ "$(rg -c '^tB ' "$SENT")" = 1 ] || fail "1508 outbox: a landed report was sent again: $(cat "$SENT")"
pass "1508: a landed report leaves the outbox through hw outbox flush, not resent"

# E. no site of an exit 5 guesses any more: the fact the settler will state is what every message says
# channel-send and the invokers are links to the binary: their texts are in these sources
SITES=(core/t3_ruling.go core/t4_next_run.go core/hw_chan.go core/t3_outbox.go core/outbox.go core/status_quiet.go
  core/t4_done_guard.go core/channel_send_help.txt $(cd "$ROOT" && ls core/invokers/*.go core/channel_send*.go | grep -v '_test\.go$'))
[ -f "$ROOT/core/invokers/done.go" ] && [ -f "$ROOT/core/channel_send.go" ] || fail "1508 wording: the sources of the linked commands moved"
OLD='MAY already|may already be (in|there)|UNCERTAIN \(channel-send|(persistence|ingestion|submission) is UNCONFIRMED|receiver ingestion UNCONFIRMED|blind-retry|read (that|the (brainer.s|receiving)) pane|read it with `hc read'
left=$(cd "$ROOT" && rg -n "$OLD" "${SITES[@]}" || true)
[ -z "$left" ] || fail "1508 wording: an exit 5 still guesses where it says the fact:
$left"
pass "1508: no exit-5 message guesses (MAY already / UNCERTAIN / read the pane)"
