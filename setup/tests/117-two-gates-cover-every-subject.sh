#!/usr/bin/env bash
# The fast/slow gate split: every subject file is classified, the split is
# derived from setup/suite-data/test-budgets.json (never a hand-kept list), and
# the hooks are wired to it.
#
# suite-timing: retry-once — it reads the clock; measured 2026-09-30: red under load 11-13 from other lanes, green alone.
#
# Run alone while working on this subject:
#     bash setup/tests/117-two-gates-cover-every-subject.sh
#
# Companion coverage: setup/tests/118-verify-timeout-coherence.sh (the
# _VERIFY_TIMEOUT/full-suite mismatch) and setup/tests/119-the-gate-does-not-
# break-the-push.sh (pre-push's cached-verdict mandatory-coverage mechanism —
# also 112's subject now that pre-push no longer runs the suite inline). Run
# all four:
#     for f in 117 112 118 119; do bash setup/tests/$f-*.sh; done
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

# ── 1. THE REAL, COMMITTED MANIFEST COVERS EVERY FILE ON DISK ───────────────
# This is the invariant itself, checked against production data: a file that
# stopped being classified is a file that stopped running in either gate, and
# that must fail loudly rather than default silently into one side.
BUDGETS="$ROOT/setup/suite-data/test-budgets.json"
[ -f "$BUDGETS" ] || fail "gate: $BUDGETS is missing — this is what foreman-dev measure-tests produces"
python3 - "$BUDGETS" "$ROOT/setup/tests" <<'PY' || exit 1
import json, pathlib, sys
budgets = json.loads(pathlib.Path(sys.argv[1]).read_text())
tests_dir = pathlib.Path(sys.argv[2])
on_disk = sorted(p.name for p in tests_dir.glob("[0-9][0-9]*-*.sh"))
listed = sorted(budgets["files"].keys())
if on_disk != listed:
    missing = sorted(set(on_disk) - set(listed))
    extra = sorted(set(listed) - set(on_disk))
    print(f"not ok - gate: budgets.json and tests/ disagree — missing={missing} extra={extra}", file=sys.stderr)
    sys.exit(1)
print(f"ok - gate: setup/suite-data/test-budgets.json classifies all {len(on_disk)} subject files on disk, 1:1")
PY
threshold="$(python3 -c "import json; print(json.load(open('$BUDGETS'))['fast_gate_threshold_seconds'])")"
[ -n "$threshold" ] || fail "gate: no fast_gate_threshold_seconds in $BUDGETS — the threshold has no owner"
pass "gate: the fast gate threshold is a single named value in the manifest ($threshold s), not a hand-kept list"
