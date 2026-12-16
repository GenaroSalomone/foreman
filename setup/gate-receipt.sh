# gate-receipt.sh — an executor's own gate run leaves its row in the run receipt (receipt-records-gate). Sourced by test-hw and go-test-core.sh.
#
# WHY. Review-agility rule 3: a reviewer does not re-run a gate the builder already ran green on the same head. It read a verdict file only the
# pinned line's exact, clean-at-start run left, and the receipts carried the gate in 19 of 366 runs: 132 of 273 reviews re-ran a gate the builder
# had green (28.4 h, release-170-audit). The run that proves it is the gate itself, so the gate writes the row, and the executor remembers nothing.
#
#   gate_receipt_begin <checkout> <command line> [<paths file>]   at the start: the head, the tree, whether the checkout is clean and the paths file fresh
#   gate_receipt_end <exit status>                 at the end: ONE row `gate_run` in $HW_WORKDIR/.hw/$HW_RUN/receipt.jsonl, once
#
# The row (the receipt's own key/value/source/at, plus the fields a reader matches on): cmd, head, tree, exit, seconds, clean. `clean` is true only
# when the checkout held nothing uncommitted and was on the same head at the start AND at the end: a dirty run, or one a commit moved, is
# recorded as it was and is never evidence for a head (core/t6_review.go reviewGateGreen reads only clean, exit 0, the reviewed tree). So is a touched run whose paths
# file is not byte-equal to a fresh `git diff --name-only $(git merge-base HEAD main)` (a stale or hand-narrowed file selected other subjects: the same rule the
# hw-cmd-verified stage of test-hw applies); a merge-base that cannot be read cannot prove it either.
# Nothing is written outside an hw executor (HW_TASK, HW_WORKDIR, HW_RUN) or inside a nested runner.

_gr_state() { # <checkout> → "<head> <tree> <1 when nothing is uncommitted, else 0>"
  local ids dirty
  ids="$(git -C "$1" rev-parse 'HEAD^{commit}' 'HEAD^{tree}' 2>/dev/null)" || return 1
  dirty="$(git -C "$1" status --porcelain --untracked-files=normal 2>/dev/null)" || return 1
  printf '%s %s %s' "${ids%%$'\n'*}" "${ids#*$'\n'}" "$([ -z "$dirty" ] && echo 1 || echo 0)"
}

gate_receipt_begin() { # <checkout> <command line> [<paths file>]
  local base
  GR_START=""; GR_DONE=""; GR_LIVE="$1"; GR_CMD="$2"; GR_STALE=""
  [ -n "${HW_TASK:-}" ] && [ -n "${HW_WORKDIR:-}" ] && [ -n "${HW_RUN:-}" ] && [ -z "${TEST_HW_NESTED:-}" ] && [ -d "$HW_WORKDIR/.hw/$HW_RUN" ] || return 0
  GR_T0="$(date +%s)"
  GR_START="$(_gr_state "$GR_LIVE")" || GR_START=""
  [ -z "${3:-}" ] || { base="$(git -C "$GR_LIVE" merge-base HEAD main 2>/dev/null)" && cmp -s <(git -C "$GR_LIVE" diff --name-only "$base" 2>/dev/null) "$3"; } || GR_STALE=1
}

gate_receipt_end() { # <exit status>
  [ -n "${GR_START:-}" ] && [ -z "${GR_DONE:-}" ] || return 0
  GR_DONE=1
  local end clean=0 head tree
  end="$(_gr_state "$GR_LIVE")" || end=""
  read -r head tree _ <<<"$GR_START"
  [ "$end" = "$GR_START" ] && [ "${end##* }" = 1 ] && [ -z "${GR_STALE:-}" ] && clean=1
  python3 -I -c 'import datetime, json, sys
cmd, head, tree, clean, rc, secs, path = sys.argv[1:8]
at = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
row = {"key": "gate_run", "value": "%s exited %s on head %s%s in %s s" % (cmd, rc, head[:12], "" if clean == "1" else " (checkout not clean or paths file not the fresh diff: no evidence for a head)", secs),
       "source": "setup/gate-receipt.sh: the executor'"'"'s own gate run, recorded by the run itself", "at": at,
       "cmd": cmd, "head": head, "tree": tree, "exit": int(rc), "seconds": int(secs), "clean": clean == "1"}
with open(path, "a") as f: f.write(json.dumps(row) + "\n")' \
    "$GR_CMD" "$head" "$tree" "$clean" "$1" "$(( $(date +%s) - GR_T0 ))" "$HW_WORKDIR/.hw/$HW_RUN/receipt.jsonl" 2>/dev/null || true
}
