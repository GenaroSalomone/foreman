#!/usr/bin/env bash
# A SUBJECT WHOSE RESULT CHANGES WITH THE CALLER'S ENVIRONMENT IS NOT
# MEASURING THE TREE.
#
# THE CLAIM, and it is bigger than any list of variable names: `./test-hw` must
# give the same answer to a brainer and to an executor. A green that holds only
# for whoever happened to run it is not a green — the same disease as a green
# that held only in one working tree (0fc237f, 2026-09-02).
#
# FOUR INSTANCES, all the same shape — the first three in one day:
#   · HW_INVOKER_PANE      — hw honours an exported pane ahead of every
#                            heuristic, so the suite passed for a brainer and
#                            died for every executor.
#   · HW_CHAINING_ENABLED  — read environment-first, so 23's fixture was
#                            overridden by whatever the running pane exported.
#   · HW_CHAINING_LEASE_*  — measured 2026-09-02. `hw` exports FOUR chaining
#                            variables into a `--keep-pane` executor and
#                            _common.sh named ONE. With the lease variable still
#                            set, `done-invoker` starts a bounded lease by
#                            calling `hw chaining-lease-start`, and
#                            24-done-closes-delivered.sh — which asserts that
#                            chaining invokes `hw` for NOTHING, and is right to —
#                            failed. Result: 1140 ok / exit 0 for a brainer,
#                            abort at 406 ok for a chained executor, same tree.
#                            A second-vendor reviewer returned NO SHIP for 24 by
#                            the same mechanism, and a five-commit bisect
#                            measured the runner's environment instead of any
#                            commit.
#
#   · A SECOND RUNNER, and the fourth instance — measured 2026-09-08.
#                            `setup/test-channel-send` is not globbed by
#                            ../test-hw; pre-commit runs it separately whenever a
#                            commit touches channel-send or an invoker. It had
#                            the ENUMERATION this file exists to have replaced —
#                            `unset HW_CHAINING_ENABLED HW_DONE_KEEP_PANE`, two
#                            of the four chaining names. With
#                            HW_CHAINING_LEASE_SECONDS still set, done-invoker's
#                            chaining branch takes CHAINING_LEASE=1, which owes a
#                            lease and therefore needs `hw`, so its "chaining
#                            reports with no hw at all" case REFUSED — correctly.
#                            38 ok for a brainer, `not ok` for every executor,
#                            same tree. It was found when an executor's own
#                            commit was blocked by it, and the red looked like a
#                            regression in that executor's work.
#
# So the first two were fixed by adding a name, the third happened anyway, and
# the fourth happened in the file nobody had swept.
# This subject exists because the missing name was never the defect: enumerating
# what to REMOVE has to track a file in another directory that other agents
# edit. _common.sh now sweeps the whole `HW_*` prefix and keeps a short list of
# names this directory OWNS, which is the same list inverted — and this file is
# what fails if that inversion is ever undone.
#
# HOW IT PROVES IT, and it is the method every claim today rested on: run the
# same thing twice, once under a deliberately polluted environment, and require
# the two to be IDENTICAL. Not "polluted still passes" — identical, because a
# subject that passes for a different reason has still stopped measuring the
# tree.
#
# THE POLLUTION INCLUDES A NAME NOBODY HAS INVENTED. `HW_CHAINING_FUTURE_KNOB`
# is what separates this from a fourth round of the same bug: an allowlist
# cannot know it, a prefix sweep does not need to.
#
# Run it alone while working on this subject:
#
#     bash setup/tests/54-the-suite-is-environment-independent.sh
#
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

CLAIMS=0
claim() { CLAIMS=$((CLAIMS + 1)); pass "$1"; }

TESTS_DIR="$ROOT/setup/tests"
COMMON="$TESTS_DIR/_common.sh"

# EXACTLY WHAT A CHAINED EXECUTOR CARRIES, taken from hw's own run env, plus one
# invented name. Kept as a function rather than a list of `-u` flags because it
# is used both to pollute and to name what pollution means.
pollute() { # pollute <command...>
  env HW_CHAINING_ENABLED=1 \
      HW_CHAINING_LEASE_SECONDS=14400 \
      HW_CHAINING_LEASE_REASON='a lease reason from the running pane' \
      HW_CHAINING_LEASE_HOLDER=wPOLLUTE:pB \
      HW_CHAINING_FUTURE_KNOB=1 \
      HW_DONE_KEEP_PANE=1 \
      HW_INVOKER_PANE=wPOLLUTE:pB \
      HW_WORKDIR=/nonexistent/pollution \
      HW_RUN=pollution-run \
      HW_PROJECT=pollution \
      HW_TASK=pollution \
      HW_ARTIFACTS=/nonexistent/pollution/artifacts \
      HW_NEXT_WAIT_MS=1 \
      HW_INVOKER_WAIT_MS=1 \
      WORK="$TMP/ambient-work" \
      ENGRAM_PROJECT=pollution \
      AGENT_BROWSER_NAMESPACE=hw-pollution \
      "$@"
}
# The brainer-shaped side: none of the above present at all.
clean() { # clean <command...>
  env -u HW_CHAINING_ENABLED -u HW_CHAINING_LEASE_SECONDS \
      -u HW_CHAINING_LEASE_REASON -u HW_CHAINING_LEASE_HOLDER \
      -u HW_CHAINING_FUTURE_KNOB -u HW_DONE_KEEP_PANE -u HW_INVOKER_PANE \
      -u HW_WORKDIR -u HW_RUN -u HW_PROJECT -u HW_TASK -u HW_ARTIFACTS \
      -u HW_NEXT_WAIT_MS -u HW_INVOKER_WAIT_MS \
      -u WORK -u ENGRAM_PROJECT -u AGENT_BROWSER_NAMESPACE \
      "$@"
}

# ── C01. the sweep reaches every member of the family, invented ones included ─
#
# Driven through a probe that sources the REAL _common.sh the way a subject
# does, then reports what survived. This is the direct claim about the harness;
# the subject-level claims below are the consequence.
cat > "$TMP/probe.sh" <<PROBE
#!/usr/bin/env bash
. "$COMMON"
for n in HW_CHAINING_ENABLED HW_CHAINING_LEASE_SECONDS HW_CHAINING_LEASE_REASON \\
         HW_CHAINING_LEASE_HOLDER HW_CHAINING_FUTURE_KNOB HW_DONE_KEEP_PANE \\
         HW_INVOKER_PANE HW_WORKDIR HW_RUN HW_PROJECT HW_TASK HW_ARTIFACTS \\
         WORK ENGRAM_PROJECT AGENT_BROWSER_NAMESPACE; do
  eval "v=\\\${\$n:-<swept>}"
  printf '%s=%s\n' "\$n" "\$v"
done
printf 'KEPT_UNSTICK=%s\n' "\${HW_UNSTICK_BIN:-<swept>}"
printf 'KEPT_SOURCE=%s\n' "\${HW_SOURCE:-<swept>}"
printf 'KEPT_DRIFT=%s\n' "\${HW_CHECK_LIVE_REVIEW_DRIFT:-<swept>}"
printf 'KEPT_BINDING=%s\n' "\${HW_CHECK_LIVE_REVIEW_BINDING:-<swept>}"
PROBE

PROBE_OUT="$(pollute HW_UNSTICK_BIN=/keep/unstick HW_SOURCE=/keep/source \
              HW_CHECK_LIVE_REVIEW_DRIFT=1 HW_CHECK_LIVE_REVIEW_BINDING=1 \
              bash "$TMP/probe.sh" 2>&1)"
survivors="$(printf '%s\n' "$PROBE_OUT" | grep -v '=<swept>$' | grep -v '^KEPT_' || true)"
[ -z "$survivors" ] || fail "C01: pane state survived _common.sh: $(printf '%s' "$survivors" | tr '\n' ' ')"
claim "C01 caller state is swept, including WORK and an invented HW_CHAINING_FUTURE_KNOB"

# ── C02. and the sweep does NOT eat the harness's own inputs ────────────────
#
# NOT A NICETY. HW_CHECK_LIVE_REVIEW_DRIFT and HW_CHECK_LIVE_REVIEW_BINDING gate
# an OPTIONAL LIVE ARM in 31 and 36. Sweeping them would silently turn a
# deliberate opt-in off — "an arm nobody runs is not coverage", which is the
# failure the runner's mutation-coverage check was written for. A fix that caused that would
# be worse than the bug it fixed.
for k in "KEPT_UNSTICK=/keep/unstick" "KEPT_SOURCE=/keep/source" \
         "KEPT_DRIFT=1" "KEPT_BINDING=1"; do
  case "$PROBE_OUT" in
    *"$k"*) : ;;
    *) fail "C02: the sweep ate a deliberate harness input ($k): $PROBE_OUT" ;;
  esac
done
claim "C02 the four names this directory owns as inputs survive, so no live arm is silently disabled"

# ── THE SIX LONG RUNS START HERE, TOGETHER ─────────────────────────────────
#
# C03, C04 and C05 each drive a real subject or runner twice, once per
# environment, and every one of those six runs owns its mktemp directory and
# binds its own port — none reads another. One after another they were most of
# this file's 76s (measured 2026-09-23); launched together they cost the
# longest of them. Each lands in $BG/<name> with its exit status in
# $BG/<name>.rc, and is judged below in the original order, unchanged.
BG="$TMP/bg"; mkdir -p "$BG"
bg_run() { # bg_run <name> <normaliser> <env wrapper> <command...>
  local _n="$1" _norm="$2" _wrap="$3"; shift 3
  # EACH RUN GETS ITS OWN TMPDIR, because the invokers these subjects drive take
  # a lock at $TMPDIR/hw-invoker-<HW_RUN>.lock, and 24 names every case
  # HW_RUN=run, a name other subjects in the same pool also use. On a shared
  # TMPDIR the two runs of 24 here, or 24 and any other holder, serialise on one
  # lock, and a waiter that reads the holder's pid just before a clean release
  # prints "breaking an invoker lock whose holder is gone" into the case's
  # output. Measured 2026-09-23: that line lands first in close-failed's out and
  # 24's `head -1` assertion goes red, so this subject reported an environment
  # difference that was lock traffic. TMPDIR is not pane state, it is identical
  # in shape on both sides, and tmp_norm/cs_norm already erase the paths under it.
  mkdir -p "$BG/$_n.tmp"
  # The status is written from INSIDE the pipeline's left side (a subshell of
  # its own) to a part file, and renamed once the normaliser has finished, so
  # bg_get never reads a status whose output is still being written.
  ( { _rc=0; "$_wrap" env TMPDIR="$BG/$_n.tmp" "$@" 2>&1 || _rc=$?; printf '%s' "$_rc" > "$BG/$_n.rc.part"; } | "$_norm" > "$BG/$_n"
    mv -f "$BG/$_n.rc.part" "$BG/$_n.rc" ) &
}
bg_get() { # bg_get <name> — its output; a run that exited non-zero fails here
  while [ ! -f "$BG/$1.rc" ]; do sleep 0.2; done
  [ "$(cat "$BG/$1.rc")" = 0 ] || fail "$1 exited $(cat "$BG/$1.rc"), so its output is not an answer: $(tail -5 "$BG/$1")"
  cat "$BG/$1"
}
tmp_norm() { sed 's|/[^ ]*hw-test\.[A-Za-z0-9]*|<TMP>|g'; }
for _s in 24-done-closes-delivered.sh; do
  bg_run "${_s%%-*}-clean"   tmp_norm clean   bash "$TESTS_DIR/$_s"
  bg_run "${_s%%-*}-polluted" tmp_norm pollute bash "$TESTS_DIR/$_s"
done
# ── C03/C04. real subjects give the SAME answer either way ──────────────────
#
# The claim is identity, not success. One subject is driven: the one the
# incident was found in (the one that documented the previous instance, 23, went
# with bin/invoker-common.sh). Output is compared byte for byte after stripping the one thing
# that legitimately differs between two runs — the mktemp path each run gets.
#
# WHY NOT THE WHOLE SUITE: it takes minutes and would make this subject the
# slowest thing in the run. This one carries the documented instance, and
# C01 above is what generalises to the family.
same_both_ways() { # <subject file> <label>
  local subj="$1" label="$2" a b
  a="$(bg_get "${subj%%-*}-clean")"
  b="$(bg_get "${subj%%-*}-polluted")"
  if [ "$a" = "$b" ]; then
    claim "C0x $label gives byte-identical output to a brainer and to a chained executor"
    return 0
  fi
  fail "C0x $label DIFFERS by environment — clean vs polluted: $(diff <(printf '%s\n' "$a") <(printf '%s\n' "$b") | head -6 | tr '\n' ' ')"
}
same_both_ways 24-done-closes-delivered.sh "24 (where the lease leak was found)"

# ── MUTANTS ─────────────────────────────────────────────────────────────────
#
# Killed by text ONLY THE MUTANT PRODUCES. The mutation target is _common.sh
# itself, so each mutant is a COPY of the tests directory with a patched
# _common.sh — the real one is never touched, which is the rule the herdr-rpc
# incident produced: a fixture goes in a temp dir, never over the file.
# Each mutant edits the line a `# MUTATION-ANCHOR: 54-Mnn` marker in _common.sh
# (or in setup/test-channel-send) declares, not the prose it mutates; see
# mutate_anchor in _common.sh.
mutant_tests() { # <name> → MUTANT_DIR, a copy of the tests directory whose _common.sh the next mutate_anchor edits
  # Split: bash 3.2 does not make `name` visible to a later assignment in the
  # SAME `local` statement, so the one-liner dies under set -u.
  local name="$1"
  local dir="$TMP/mutant-$name"
  mkdir -p "$dir"
  cp "$TESTS_DIR"/*.sh "$dir/"
  MUTANT_DIR="$dir"
}

# M01 — the prefix sweep reverted to the three-name allowlist that shipped this
# morning. This is the pre-fix state exactly, and the mutant announces itself so
# a run that never reached the line is VACUOUS rather than dead.
mutant_tests M01; mutate_anchor 54-M01 "$MUTANT_DIR/_common.sh" \
  'printf "M01-ALLOWLIST-RESTORED\n" >&2; unset HW_INVOKER_PANE HW_CHAINING_ENABLED HW_DONE_KEEP_PANE 2>/dev/null || true; for _v in ; do'
# The probe is re-pointed at the MUTANT's _common.sh, never the real one.
sed "s|$COMMON|$MUTANT_DIR/_common.sh|" "$TMP/probe.sh" > "$MUTANT_DIR/probe-m01.sh"
out="$(pollute bash "$MUTANT_DIR/probe-m01.sh" 2>&1 || true)"
case "$out" in
  *'HW_CHAINING_LEASE_SECONDS=14400'*) : ;;
  *) fail "M01 VACUOUS: the lease variable did not survive the reverted allowlist, so this arm is not reproducing the incident — out: $(printf '%s' "$out" | tail -3 | tr '\n' ' ')" ;;
esac
saw_mutant "M01 reverts the sweep to the three-name allowlist, and the lease variable survives again" "$out" \
  'M01-ALLOWLIST-RESTORED'

# M02 — the sweep kept, but the inverted list dropped, so it eats the harness's
# own inputs and silently disables 31's and 36's live arms. The mutant is the
# plausible over-correction, which is why it needs its own arm.
mutant_tests M02; mutate_anchor 54-M02 "$MUTANT_DIR/_common.sh" \
  'printf "M02-INPUTS-NOT-SPARED\n" >&2; _HW_TEST_INPUTS=" HW_CORE HW_IMPL "'   # the core stays spared: swept too, _common.sh stops (hw-core is required) before the probe reports anything
sed "s|$COMMON|$MUTANT_DIR/_common.sh|" "$TMP/probe.sh" > "$MUTANT_DIR/probe-m02.sh"
out="$(pollute HW_UNSTICK_BIN=/keep/unstick HW_CHECK_LIVE_REVIEW_DRIFT=1 \
        bash "$MUTANT_DIR/probe-m02.sh" 2>&1 || true)"
case "$out" in
  *'KEPT_DRIFT=<swept>'*) : ;;
  *) fail "M02 SURVIVED: the live-arm gate was still spared with the input list emptied: $(printf '%s' "$out" | grep KEPT_ | tr '\n' ' ')" ;;
esac
saw_mutant "M02 empties the spared-input list, so a deliberate live-arm opt-in is swept away" "$out" \
  'M02-INPUTS-NOT-SPARED'

# M03 — the two non-HW_ names dropped. They are outside the prefix, so nothing
# else covers them, and both are pane state that hw bakes in.
mutant_tests M03; mutate_anchor 54-M03 "$MUTANT_DIR/_common.sh" \
  'printf "M03-NON-PREFIX-NAMES-DROPPED\n" >&2'
sed "s|$COMMON|$MUTANT_DIR/_common.sh|" "$TMP/probe.sh" > "$MUTANT_DIR/probe-m03.sh"
out="$(pollute bash "$MUTANT_DIR/probe-m03.sh" 2>&1 || true)"
case "$out" in
  *'ENGRAM_PROJECT=pollution'*) : ;;
  *) fail "M03 VACUOUS: ENGRAM_PROJECT did not survive, so the mutated line may never have run — out: $(printf '%s' "$out" | tail -3 | tr '\n' ' ')" ;;
esac
saw_mutant "M03 drops the two names outside the HW_ prefix, and pane state survives again" "$out" \
  'M03-NON-PREFIX-NAMES-DROPPED'

[ "$CLAIMS" -ge 1 ] || fail "no behaviour claims were made"
printf 'coverage - %s behaviour claims, %s dedicated production mutants\n' "$CLAIMS" 3
