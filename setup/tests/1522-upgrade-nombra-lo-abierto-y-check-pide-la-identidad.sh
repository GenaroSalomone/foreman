#!/usr/bin/env bash
# gate-when: ^(install\.sh|lib/hw/deps\.sh|setup/tests/1522-[^/]*\.sh)$ — upgrade names open tasks and live leases; --check warns about git identity
#
# Two things a user test of 2.0 found silent: `upgrade` ran over open terminals and a live lease and printed nothing, and
# `--check` listed every fix but the git identity an executor's commit needs.
#
# Run alone:  bash setup/tests/1522-upgrade-nombra-lo-abierto-y-check-pide-la-identidad.sh
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"
. "$(dirname "${BASH_SOURCE[0]}")/_install_prereqs.bash"
unset HERDR_APP_HOME HW_BRAIN_ROOT HW_PROJECTS_JSON CLAUDE_CONFIG_DIR FOREMAN_UPGRADE_TARGET FOREMAN_INSTALLED_FROM
SUBJECT="${SUBJECT_ROOT:-$ROOT}"
export ENGRAM_PORT=9 ENGRAM_DATA_DIR="$TMP/engram" FOREMAN_NO_CORE=1
install_prereq_stubs; export PATH="$STUBS:$PATH"; install_prereq_home
BR="$HOME/brain"; REPO="$HOME/code/myapp"; mkdir -p "$REPO"
( cd "$REPO" && git init -q -b main && echo hi > README.md && git add . && git commit -q -m base )

git config --global --unset user.name
bash "$SUBJECT/install.sh" --brain "$BR" --check > "$TMP/out" 2>&1 || true
grep -q "WARN  git has no user.name" "$TMP/out" || { cat "$TMP/out" >&2; fail "--check says nothing about a missing git identity"; }
git config --global user.name t
bash "$SUBJECT/install.sh" --brain "$BR" --check > "$TMP/out" 2>&1 || true
grep -q "git has no user.name" "$TMP/out" && fail "--check warns about an identity that is set"

bash "$SUBJECT/install.sh" --brain "$BR" --lane myapp --repo "$REPO" > "$TMP/out" 2>&1 || { cat "$TMP/out" >&2; fail "install failed"; }
run() {  # <lane> <task> — a run directory as hw leaves it; prints it
  local r="$HOME/work/$1/$2/.hw/20261222-100000-1"; mkdir -p "$r"; echo '{}' > "$r/receipt.jsonl"; echo "$r"
}
run myapp working >/dev/null
r="$(run myapp leased)"; : > "$r/done"; printf 'until=%s\nstate=live\n' "$(($(date +%s) + 3600))" > "$r/chaining-lease"
r="$(run myapp closed)"; : > "$r/done"; : > "$r/closed-ok"
r="$(run myapp reported)"; : > "$r/done"
bash "$SUBJECT/install.sh" upgrade --brain "$BR" --dry-run > "$TMP/out" 2>&1 || { cat "$TMP/out" >&2; fail "upgrade --dry-run failed"; }
line="$(grep '  open  ' "$TMP/out" || true)"
[[ "$line" == *"2 task(s)"* && "$line" == *"myapp working (no report yet)"* && "$line" == *"myapp leased (lease until "* ]] \
  || { cat "$TMP/out" >&2; fail "upgrade does not name the open task and the live lease"; }
[[ "$line" != *closed* && "$line" != *reported* ]] || fail "upgrade names a task that is over: $line"
FOREMAN_UPGRADE_TARGET=1 bash "$SUBJECT/install.sh" upgrade --brain "$BR" > "$TMP/out" 2>&1 || { cat "$TMP/out" >&2; fail "upgrade refused over open tasks"; }
awk '/  open  /{o=NR} /^mechanism/{m=NR} END{exit !(o && m && o<m)}' "$TMP/out" || { cat "$TMP/out" >&2; fail "the open tasks are not named before the upgrade writes"; }
pass "upgrade names what is open before it writes, and --check asks for the git identity"
