#!/usr/bin/env bash
# Upgrading foreman is one command: the 2.4.0 installer's own `upgrade` ends on this tree
#
# WHAT THIS HOLDS, over an empty HOME, with releases served as file:// tarballs (the network is never touched):
#
#   1. a brain installed by the real 2.4.0 installer, upgraded by its own `upgrade`, ends as a working install of
#      this tree with the same flags, the person's hand edits intact, and the release's "Highlights" printed;
#   2. release-check, which `hw status` prints, says a newer release exists in one line, asks once a day, and is
#      silent offline, with no record, when current, and when turned off.
#
# The refusals, --dry-run, --to and the 1.x stop are Go tests: core/internal/setup/upgrade_test.go.
#
# Run alone:  bash setup/tests/680-actualizar-es-un-comando.sh
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"
. "$(dirname "${BASH_SOURCE[0]}")/_install_prereqs.bash"
unset HW_BRAIN_ROOT HW_PROJECTS_JSON CLAUDE_CONFIG_DIR \
      FOREMAN_VERSION FOREMAN_INSTALL_CMD FOREMAN_INSTALLED_FROM FOREMAN_UPGRADE_TARGET \
      FOREMAN_NO_UPDATE_CHECK FOREMAN_LATEST_URL FOREMAN_TARBALL_BASE
SUBJECT="${SUBJECT_ROOT:-$ROOT}"
export ENGRAM_PORT=9 ENGRAM_DATA_DIR="$TMP/engram"   # never 7437
export TMPDIR="$TMP"

# ── a HOME with the prerequisites met (572's stubs) ─────────────────────────
install_prereq_stubs
cat > "$STUBS/herdr" <<'STUB'
#!/usr/bin/env bash
[ "$1 $2" = "integration status" ] && { echo "claude: current (x)"; exit 0; }
case "${1:-} ${2:-}" in
  "workspace list") echo '{"result":{"workspaces":[]}}' ;;
  "pane list")      echo '{"result":{"panes":[]}}' ;;
  "agent list")     echo '{"result":{"type":"agent_list","agents":[]}}' ;;
esac
exit 0
STUB
export PATH="$STUBS:$PATH"
install_prereq_home
REPO="$HOME/code/myapp"; mkdir -p "$REPO"
TMPR="$(cd -P "$TMP" && pwd)"; RREPO="$(cd -P "$REPO" && pwd)"   # the installer records real paths
( cd "$REPO" && git init -q -b main && echo hi > README.md && git add . && git commit -q -m base )

# ── two fake releases, as the tarballs GitHub serves for a tag ──────────────
REL="$TMP/releases"; mkdir -p "$REL"
runner_manifest() { [ "$SUBJECT" = "$ROOT" ] && [ -n "${TEST_HW_TRACKING_MANIFEST:-}" ] && [ "${TEST_HW_GIT_USABLE:-0}" = 1 ]; }   # the runner handed over the tracked set of this very tree
copy_tree() {  # <dst> — the file set a release ships: the manifest's `include` paths, then the overlay over the root (setup/export/generate, without git)
  # The whole tracked tree (15.8k files, 110 MB) was copied 2x per build_releases and 6 builds ran: 307 s alone, almost all of it file copies.
  # The set is generate's own: classify.py's include list (it strips and validates the manifest lines) and the TRACKED overlay files, so the fixture cannot drift from the release.
  mkdir -p "$1"
  local tracked="$TMP/subject-tracked" inc="$TMP/subject-include" ovl="$TMP/subject-overlay"
  if [ ! -s "$inc" ]; then  # the lists are the subject's, the same for every build: made once
    # The tracked set: the runner's manifest (its snapshot has no .git), else git, else the tree's own files (a `git archive` export holds only tracked ones).
    if runner_manifest; then cp "$TEST_HW_TRACKING_MANIFEST" "$tracked"  # classify.py reads its JSON
    elif git -C "$SUBJECT" rev-parse --git-dir >/dev/null 2>&1; then git -C "$SUBJECT" -c core.quotePath=false ls-files > "$tracked"
    else ( cd "$SUBJECT" && find . -type f -print | cut -c3- ) > "$tracked"; fi
    python3 -I "$SUBJECT/setup/export/classify.py" "$SUBJECT/setup/export/manifest" "$SUBJECT" --tracked "$tracked" "$inc" > /dev/null || fail "classify.py refused the manifest of $SUBJECT"
    python3 -I - "$tracked" > "$ovl" <<'PY'
import json, sys
raw = open(sys.argv[1], encoding="utf-8").read()
paths = json.loads(raw)["tracked"] if raw.lstrip().startswith("{") else raw.splitlines()
o = "setup/export/overlay/"
sys.stdout.write("".join(p[len(o):] + "\0" for p in paths if p.startswith(o) and not p.startswith(o + "changes/")))
PY
  fi
  ( cd "$SUBJECT" && tar --null -T "$inc" -cf - ) | tar -xf - -C "$1"
  tar -C "$SUBJECT/setup/export/overlay" --null -T "$ovl" -cf - | tar -xf - -C "$1"
}
package() {  # <tree> <tag> — <tree> becomes <REL>/<tag>.tar.gz, one top directory like GitHub's
  local top="$TMP/pkg/$2/foreman-${2#v}"
  rm -rf "$TMP/pkg/$2"; mkdir -p "$TMP/pkg/$2"; cp -R "$1" "$top"
  tar -czf "$REL/$2.tar.gz" -C "$TMP/pkg/$2" "foreman-${2#v}"
}
# v1.0.0 is the real 2.4.0, from this repository's history (a tag, in the public one); v2.5.0 is this tree as a release ships it.
OLD=""
for rev in dbdd28aee v2.4.0; do git -C "$LIVE_ROOT" cat-file -e "$rev^{commit}" 2>/dev/null && { OLD="$rev"; break; }; done
V1="$TMP/rel-v1"; mkdir -p "$V1"
if [ -n "$OLD" ]; then git -C "$LIVE_ROOT" archive "$OLD" | tar -xf - -C "$V1"; fi
copy_tree "$TMP/rel-v2"; stage_core "$TMP/rel-v2"; : > "$TMP/rel-v2/bin/probe-new-release"
printf '# foreman v2.5.0\n\n## Highlights\n\n- THE-NEW-RELEASE-IN-SHORT\n' > "$TMP/rel-v2/docs/RELEASE-NOTES.md"
package "$TMP/rel-v2" v2.5.0
printf '{"tag_name":"v2.5.0"}\n' > "$REL/latest.json"
export FOREMAN_LATEST_URL="file://$REL/latest.json" FOREMAN_TARBALL_BASE="file://$REL"

# ── 1. installed by 2.4.0, edited by hand, upgraded by 2.4.0's own command ───
BR="$TMPR/main/brain"; BINX="$TMPR/main/bin-x"
if [ -n "$OLD" ]; then
  export HERDR_APP_HOME="$TMP/herdr-app"; mkdir -p "$HERDR_APP_HOME"
  set +e; out="$(cd "$TMP" && FOREMAN_NO_CORE=1 FOREMAN_VERSION=v2.4.0 bash "$V1/install.sh" --brain "$BR" --lane myapp --repo "$REPO" --base main \
    --operator "Ada L" --min-model sonnet --requested-by required --bin-dir "$BINX" --permissions ask < /dev/null 2>&1)"; rc=$?; set -e
  [ "$rc" = 0 ] || fail "2.4.0 did not install (rc=$rc): $(printf '%s' "$out" | tail -8)"
  printf 'MINE\n' >> "$BR/CLAUDE.md"; printf 'MINE\n' >> "$BR/myapp/CLAUDE.md"; printf 'MINE\n' >> "$BR/myapp/decisions.md"
  printf 'bin/hw mine\n' >> "$BR/setup/suite-data/brain-guard-programs.txt"
  jq '.operator = "Grace H" | .lanes.myapp.model_floor.tier = "opus" | .lanes.myapp.brain_guard = false' "$BR/projects.json" > "$TMP/pj" && cp "$TMP/pj" "$BR/projects.json"
  set +e; uout="$(cd "$TMP" && FOREMAN_NO_CORE=1 FOREMAN_VERSION=v2.4.0 bash "$V1/install.sh" upgrade --brain "$BR" < /dev/null 2>&1)"; urc=$?; set -e
  [ "$urc" = 0 ] || fail "the 2.4.0 upgrade exited $urc: $(printf '%s' "$uout" | tail -12)"
  for f in CLAUDE.md myapp/CLAUDE.md myapp/decisions.md; do grep -qx MINE "$BR/$f" || fail "the upgrade lost the hand edit of $f"; done
  grep -qx 'bin/hw mine' "$BR/setup/suite-data/brain-guard-programs.txt" || fail "the upgrade lost the hand edit of the guard list"
  [ "$(jq -r '[.operator, .lanes.myapp.model_floor.tier, .lanes.myapp.requested_by, (.lanes.myapp.brain_guard|tostring)] | join(",")' "$BR/projects.json")" = "Grace H,opus,required,false" ] \
    || fail "the upgrade changed the edited lane table: $(jq -c . "$BR/projects.json")"
  [ "$(jq -r .version "$BR/.foreman/install.json")" = v2.5.0 ] && [ -e "$BR/bin/probe-new-release" ] || fail "the brain is not on v2.5.0: $uout"
  [ "$(cat "$HOME/.config/hw/permissions")" = ask ] && [ "$(readlink "$BINX/hw")" = "$BR/bin/hw" ] || fail "the recorded flags were not replayed"
  case "$uout" in *"upgraded v2.4.0 -> v2.5.0"*THE-NEW-RELEASE-IN-SHORT*) ;; *) fail "upgrade does not say what it did: $uout" ;; esac
  set +e; dry="$(cd "$TMP" && env -u HW_CORE -u HW_PROJECTS_JSON "$BINX/hw" help 2>&1 < /dev/null)"; drc=$?; set -e
  [ "$drc" = 0 ] || fail "hw does not run after the upgrade (rc=$drc): $dry"
  pass "a 2.4.0 brain, edited by hand, is a working v2.5.0 install after 2.4.0's own upgrade, with the edits and flags kept"
else
  echo "skip - 680: no 2.4.0 in this repository's history: the upgrade from it was not run"
fi

printf '{"tag_name":"v2.0.0"}\n' > "$REL/latest.json"
# ── 6. release-check, the line hw status prints ─────────────────────────────
CHECKER="$SUBJECT/bin/release-check"
[ -f "$CHECKER" ] || fail "no bin/release-check in $SUBJECT: hw status has nothing to ask"
RB="$TMP/rc-brain"; mkdir -p "$RB/.foreman"
printf '{"version":"v1.0.0","date":"2026-01-01T00:00:00Z"}\n' > "$RB/.foreman/install.json"
ask() { rc_out="$(python3 "$CHECKER" "$RB" 2>&1)"; rc_rc=$?; }
set +e
ask
[ "$rc_rc" = 0 ] && [ "$(printf '%s\n' "$rc_out" | wc -l | tr -d ' ')" = 1 ] && [[ "$rc_out" == "foreman v2.0.0 is out"*"has v1.0.0"* ]] \
  || fail "a newer release was not announced in one line (rc=$rc_rc): $rc_out"
printf '{"tag_name":"v3.0.0"}\n' > "$REL/latest.json"; ask
[[ "$rc_out" == "foreman v2.0.0 is out"* ]] || fail "asked twice in one day: the cached answer was not used: $rc_out"
python3 - "$RB/.foreman/latest-release.json" <<'PY'
import json, sys
p = sys.argv[1]; d = json.load(open(p)); d["checked_at"] -= 2 * 86400; json.dump(d, open(p, "w"))
PY
ask
[[ "$rc_out" == "foreman v3.0.0 is out"* ]] || fail "a day later it did not ask again: $rc_out"
printf '{"version":"v3.0.0"}\n' > "$RB/.foreman/install.json"; rm -f "$RB/.foreman/latest-release.json"; ask
[ "$rc_rc" = 0 ] && [ -z "$rc_out" ] || fail "an install already on the newest release was told about one: $rc_out"
printf '{"version":"v1.0.0"}\n' > "$RB/.foreman/install.json"; rm -f "$RB/.foreman/latest-release.json"
# with no override, it asks where the install recorded (bin/release-check names no repository itself)
printf '{"version":"v1.0.0","latest_url":"file://%s/latest.json"}\n' "$REL" > "$RB/.foreman/install.json"
printf '{"tag_name":"v2.0.0"}\n' > "$REL/latest.json"
rc_out="$(env -u FOREMAN_LATEST_URL python3 "$CHECKER" "$RB" 2>&1)"
[[ "$rc_out" == "foreman v2.0.0 is out"* ]] || fail "release-check ignored the latest_url the install recorded: $rc_out"
rm -f "$RB/.foreman/latest-release.json"; printf '{"version":"v1.0.0"}\n' > "$RB/.foreman/install.json"
rc_out="$(env -u FOREMAN_LATEST_URL python3 "$CHECKER" "$RB" 2>&1)"
[ -z "$rc_out" ] || fail "release-check guessed a place to look when none was recorded: $rc_out"
rm -f "$RB/.foreman/latest-release.json"
FOREMAN_LATEST_URL="file://$REL/nowhere.json" ask
[ "$rc_rc" = 0 ] && [ -z "$rc_out" ] || fail "offline was not silent (rc=$rc_rc): $rc_out"
FOREMAN_NO_UPDATE_CHECK=1 ask
[ -z "$rc_out" ] || fail "FOREMAN_NO_UPDATE_CHECK=1 did not silence it: $rc_out"
rm -rf "$RB/.foreman/latest-release.json" "$RB/.foreman/install.json"; ask
[ -z "$rc_out" ] && [ ! -e "$RB/.foreman/latest-release.json" ] || fail "a brain with no record was asked about: $rc_out"
set -e
pass "release-check: one line when newer, once a day, silent when current, offline, off, or with no record"

# hw status carries that line (the brain's own hw, from its own bin/)
if [ -n "$OLD" ]; then
  printf '{"tag_name":"v9.0.0"}\n' > "$REL/latest.json"; rm -f "$BR/.foreman/latest-release.json"
  set +e; st="$(cd "$TMP" && env -u HW_CORE -u HW_PROJECTS_JSON -u HW_TASK -u HW_RUN "$BINX/hw" status 2>&1 < /dev/null)"; strc=$?; set -e
  case "$st" in *"foreman v9.0.0 is out (this brain has v2.5.0)"*"install.sh upgrade --brain $BR"*) ;; *) fail "hw status (rc=$strc) does not say a newer release exists: $(printf '%s' "$st" | tail -6)" ;; esac
  pass "hw status prints the line for the brain it runs in, naming install.sh upgrade where there is no Homebrew foreman-setup"
fi
printf '{"tag_name":"v2.0.0"}\n' > "$REL/latest.json"
replace_in() {  # <file> <old> <new> — a mutation that did not apply is a failure, never a pass
  python3 -I - "$@" <<'PY' || fail "the mutation did not apply: $2 (in $1)"
import sys
p, old, new = sys.argv[1:4]
s = open(p).read()
if s.count(old) != 1: sys.exit(1)
open(p, "w").write(s.replace(old, new))
PY
}
# release-check and hw status: the same fixture, one line changed
mutate_checker() {  # <old> <new> — a copy of the subject's bin/ with release-check mutated, in $TMP/mut-bin
  rm -rf "$TMP/mut-bin"; mkdir -p "$TMP/mut-bin"; cp "$CHECKER" "$TMP/mut-bin/release-check"
  replace_in "$TMP/mut-bin/release-check" "$1" "$2"
}
mut_ask() {  # prints what the mutated checker says for: current install, then a cached day
  local b="$TMP/mut-brain"; rm -rf "$b"; mkdir -p "$b/.foreman"
  printf '{"version":"v2.0.0"}\n' > "$b/.foreman/install.json"; printf '{"tag_name":"v2.0.0"}\n' > "$REL/latest.json"
  printf 'when current: [%s]\n' "$(python3 "$TMP/mut-bin/release-check" "$b" 2>&1)"
  printf '{"version":"v1.0.0"}\n' > "$b/.foreman/install.json"; rm -f "$b/.foreman/latest-release.json"
  python3 "$TMP/mut-bin/release-check" "$b" > /dev/null 2>&1
  printf '{"tag_name":"v9.0.0"}\n' > "$REL/latest.json"
  printf 'second ask in a day: [%s]\n' "$(python3 "$TMP/mut-bin/release-check" "$b" 2>&1)"
  printf '{"tag_name":"v2.0.0"}\n' > "$REL/latest.json"
}
# survival controls: the healthy checker is silent when current, and answers from its cache
mkdir -p "$TMP/mut-bin"; cp "$CHECKER" "$TMP/mut-bin/release-check"
healthy="$(mut_ask)"
[ "$healthy" = "when current: []
second ask in a day: [foreman v2.0.0 is out (this brain has v1.0.0): install.sh upgrade --brain $TMP/mut-brain]" ] \
  || fail "the healthy release-check does not behave as the mutants assume: $healthy"
mutate_checker 'if tag and key(tag) > key(have):' 'if tag and key(tag) >= key(have):'
out="$(mut_ask)"
saw_mutant "M06 an equal version is announced as newer" "$out" "when current: [foreman v2.0.0 is out"
mutate_checker 'if isinstance(checked, (int, float)) and 0 <= now - checked < DAY:' 'if False:'
out="$(mut_ask)"
saw_mutant "M07 the cache is written and never read" "$out" "second ask in a day: [foreman v9.0.0 is out"

mutate_checker 'how(argv[1]), argv[1]))' '"foreman-setup", argv[1]))'
out="$(mut_ask)"
saw_mutant "M10 status names foreman-setup upgrade on an install that has no foreman-setup" "$out" "second ask in a day: [foreman v2.0.0 is out (this brain has v1.0.0): foreman-setup upgrade"

printf 'coverage - 680: 3 live claims, 3 mutants (3 must be named)\n'
