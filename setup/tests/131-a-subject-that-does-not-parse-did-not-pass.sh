#!/usr/bin/env bash
# MEASURED 2026-09-11, and found by accident. A comment was inserted into
# 124-an-entry-command-that-does-not-exist-is-refused.sh in the middle of a
# command substitution, leaving the file with an unterminated quote. It was
# committed, and `setup/suite-data/test-budgets.json` received `0.05s` for it — a file that
# had been taking 2.08s. 0.05s is not a fast test; it is the duration of not
# running.
#
# What this holds, on a fixture tree:
#   * setup/measure-tests.sh refuses a subject that does not PARSE and writes no budget for it (mutant M02).
#     `bash -n` is a verdict on the whole file in one pass, so no exit status of the broken subject is relied on.
#   * S3: measure-tests ends by running setup/test-budget-gate on what it measured, and is red when the gate is (mutant M03).
#
# Run alone while working on this subject:
#     bash setup/tests/131-a-subject-that-does-not-parse-did-not-pass.sh
# suite-timing: retry-once — it reads the clock; measured 2026-09-30: red under load 11-13 from other lanes, green alone.
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

# ── a fixture that really is broken ─────────────────────────────────────────
broken="$TMP/broken-subject.sh"
{ printf '#!/usr/bin/env bash\n'
  printf 'printf "ok - a line that would look like evidence\\n"\n'
  printf 'f() {\n  out="$(echo unterminated\n}\n'
  printf 'printf "ok - and another\\n"\n'; } > "$broken"
chmod +x "$broken"
bash -n "$broken" 2>/dev/null && fail "gate: the fixture parses, so it is not a broken subject"
pass "gate: the fixture does not parse, which is the condition measure-tests must catch"

root="$TMP/fakeroot"; mkdir -p "$root/setup/tests" "$root/setup/suite-data"
cp "$ROOT/setup/measure-tests.sh" "$root/setup/"
cp "$broken" "$root/setup/tests/01-broken.sh"
budget='{"fast_gate_threshold_seconds": 2.0, "files": {"01-broken.sh": {"exit": 0, "seconds": 0.05}}}'
printf '%s\n' "$budget" > "$root/setup/suite-data/test-budgets.json"

# ── measure-tests refuses to write a budget for it ──────────────────────────
set +e
out="$(cd "$root" && bash "$root/setup/measure-tests.sh" 01-broken.sh 2>&1)"; rc=$?
set -e
[ "$rc" -ne 0 ] || fail "measure-tests measured a subject that does not parse: $out"
case "$out" in
  *"does not parse, so it cannot be measured"*"no budget was written"*) pass "measure-tests refuses an unparseable subject instead of timing it" ;;
  *) fail "measure-tests' refusal does not name what is wrong: $out" ;;
esac
[ "$(cat "$root/setup/suite-data/test-budgets.json")" = "$budget" ] \
  || fail "measure-tests wrote a budget despite refusing — the manifest must record runs that happened"
pass "the budget manifest is unchanged by a refused measurement"

# ── mutants ─────────────────────────────────────────────────────────────────
# M02 — drop measure-tests' parse refusal. It must then time a file it cannot
# run and write that number as a budget, which is how 0.05s reached a commit.
mut2="$TMP/m02"; mkdir -p "$mut2"; cp -R "$root/." "$mut2/"
cp "$broken" "$mut2/setup/tests/01-broken.sh"
MUT="$mut2/setup/measure-tests.sh" python3 - <<'PY'
import os
p = os.environ["MUT"]
s = open(p, encoding="utf-8").read()
start = s.index('for f in "${TARGETS[@]}"; do\n  if ! parse_err=')
end = s.index('for f in "${TARGETS[@]}"; do\n  name=', start)
open(p, "w", encoding="utf-8").write(s[:start] + s[end:])
PY
set +e
out="$(cd "$mut2" && bash "$mut2/setup/measure-tests.sh" 01-broken.sh 2>&1)"; rc=$?
set -e
if grep -q '"01-broken.sh"' "$mut2/setup/suite-data/test-budgets.json"; then
  pass "mutant killed: M02 without the refusal measure-tests writes a budget for a file it could not run"
else
  fail "M02 survived or misfired: rc=$rc out=$out"
fi

# ── measure-tests judges what it measured (el-gate-explica-su-rojo, S3) ─────
# It ends by running setup/test-budget-gate on the manifest it just wrote: a measurement that breaks the suite's time budget is red
# HERE, not at some later fast-gate run in another commit. A stale SUITE ceiling is the cheap way to make the gate red on one fast subject.
ms="$TMP/ms"; mkdir -p "$ms/setup/tests" "$ms/setup/suite-data"
cp "$ROOT/setup/measure-tests.sh" "$ROOT/setup/test-budget-gate" "$ms/setup/"
printf '#!/usr/bin/env bash\nexit 0\n' > "$ms/setup/tests/01-fine.sh"
printf '{"fast_gate_threshold_seconds": 2.0, "files": {}}\n' > "$ms/setup/suite-data/test-budgets.json"
set +e; out="$(cd "$ms" && bash setup/measure-tests.sh 01-fine.sh 2>&1)"; rc=$?; set -e
[ "$rc" = 0 ] && case "$out" in *'ok - 1 subjects, none over'*) true ;; *) false ;; esac \
  || fail "131 S3: a clean measurement was not judged green by the budget gate (rc $rc): $out"
printf 'SUITE\t99999\n' > "$ms/setup/suite-data/test-budget-ceilings.tsv"
set +e; out="$(cd "$ms" && bash setup/measure-tests.sh 01-fine.sh 2>&1)"; rc=$?; set -e
[ "$rc" != 0 ] && case "$out" in *'not ok - SUITE ceiling'*) true ;; *) false ;; esac \
  || fail "131 S3: a measurement that breaks the budget gate was not red (rc $rc): $out"
pass "131 S3: measure-tests ends by running setup/test-budget-gate on what it measured: green when it holds, red (exit 1) and naming the line when it does not"
cp -R "$ms" "$TMP/ms-mut"; mutate_anchor 131-M03 "$TMP/ms-mut/setup/measure-tests.sh" ':'
set +e; out="$(cd "$TMP/ms-mut" && bash setup/measure-tests.sh 01-fine.sh 2>&1)"; rc=$?; set -e
[ "$rc" = 0 ] || fail "131-M03 VACUOUS: the mutant measure-tests still exited $rc: $out"
saw_mutant "131-M03 a measure-tests that does not ask the budget gate calls a broken budget green" "RC=$rc$(printf '%s' "$out" | grep -c 'SUITE ceiling' || true)" 'RC=00'
