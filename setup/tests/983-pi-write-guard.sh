#!/usr/bin/env bash
# pi's write guard (setup/briefs/pi-vendor-v1.md, piece 4): `tool_call` blocks
# bash/edit/write into a protected tree with the SAME detection as the shared
# guard (setup/guards/deny_repo_writes.py, asked per call through deny_repo_writes_ask.py: `decide`, `_inside_protected`), driven
# with pi's payload shapes and the real guards.json. And in an executor the raw
# engram server is refused in favour of the label proxy (hw_engram).
# OLD: no adapter — pi runs `echo x > <product repo>/…` unasked (live, in
# docs/pi-vendor.md: the redirect reached the shell).
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

ADAPTER="${PI_ADAPTER_SOURCE:-$ROOT/setup/pi/hw-executor.ts}"
DRIVER="$ROOT/setup/pi/test-hw-executor.mjs"
command -v node >/dev/null 2>&1 || fail "node is required to drive the pi adapter"
[ -r "$ADAPTER" ] || fail "no pi adapter at $ADAPTER — a pi executor's writes are unguarded"

# Every guard question spawns python; the runner forbids bytecode, so each would recompile the guard module (0.22 s -> 0.06 s cached).
export HW_GUARD_PYCACHE="$TMP/guard-pycache"

for env_set in "plain" "executor"; do
  if [ "$env_set" = executor ]; then set -- HW_TASK=t HW_RUN=r HW_WORKDIR="$TMP" ENGRAM_PROJECT=brain; else set --; fi
  out="$(env "$@" HW_PROJECT=setup HW_BRAIN_ROOT="$ROOT" \
    node --experimental-strip-types --no-warnings "$DRIVER" "$ADAPTER" guard 2>&1)" \
    || fail "the pi write guard did not behave ($env_set): $out"
  printf '%s\n' "$out" | while IFS= read -r l; do case "$l" in "ok - "*) pass "$env_set: ${l#ok - }" ;; esac; done
done

# A PLUGIN'S CHILD IS GUARDED TOO (setup/pi/hw-child-guard.ts). pstack's `agent` starts pi with discovery ON and no
# `-ne` (setup/vendor/plugins/pstack/pi/agents.ts), so the private agent directory's extensions/ is all a child finds;
# its one file registers the same `judge` and the same secret-read redaction, without hw-executor's default factory.
# OLD: no such file and no such registration — measured live, a pstack child's product-repo write ran unguarded
# (docs/pi-vendor.md; the report of setup/pi-plugins-parity). NEW: the same child is refused.
CHILD_GUARD="$ROOT/setup/pi/hw-child-guard.ts"
[ -r "$CHILD_GUARD" ] || fail "no child guard at $CHILD_GUARD — a plugin's children run unguarded"
out="$(env HW_PROJECT=setup HW_BRAIN_ROOT="$ROOT" \
  node --experimental-strip-types --no-warnings "$DRIVER" "$CHILD_GUARD" child-guard 2>&1)" \
  || fail "a plugin child's guard did not behave: $out"
printf '%s\n' "$out" | while IFS= read -r l; do case "$l" in "ok - "*) pass "plugin child: ${l#ok - }" ;; esac; done

# A guard that cannot load its module refuses every bash/edit/write.
out="$(HW_PROJECT=setup HW_BRAIN_ROOT="$TMP/nowhere" node --experimental-strip-types --no-warnings --input-type=module -e '
  const m = await import(process.argv[1]);
  console.log(await m.judge("bash", { command: "ls" }, "/tmp"));' "$ADAPTER" 2>&1)"
case "$out" in *"could not load"*) pass "a guard module that does not load blocks even a harmless bash call" ;; *) fail "a broken guard module let bash through: $out" ;; esac

# A PRODUCT EXECUTOR WORKS INSIDE ITS LANE'S PROTECTED TREE (Judgment Day, both
# judges). Its own worktree is writable; the lane's main checkout is not.
# OLD (6ee01860): the adapter refused every write of a product-lane executor.
pw="$(eval echo "~$(id -un)")"
# The lane is a FIXTURE this test builds, not a row read from the real guards.json:
# the exported guards.json is sanitised and carries no lane whose worktrees live
# inside its checkout, so reading the real lanes made this case pass here and fail
# in the export. The fixture is the real policy plus one lane of that shape, with
# the real guard module copied beside it (the module finds guards.json relative to
# its own path).
FX="$TMP/fxbrain"; lane=fxlane
mkdir -p "$FX/setup/guards"
cp "$ROOT/setup/guards/deny_repo_writes.py" "$ROOT/setup/guards/deny_repo_writes_ask.py" "$FX/setup/guards/"
jq '.lanes.fxlane = (.lanes.setup | .repo = "~/fx-lane/app" | .worktrees = "~/fx-lane/app/.worktrees")
    | .product_repos += ["~/fx-lane/app"]' "$ROOT/guards.json" > "$FX/guards.json"; cp "$ROOT/projects.json" "$FX/" \
  || fail "could not build the fixture lane from $ROOT/guards.json"
repo="$pw/fx-lane/app"; wts="$pw/fx-lane/app/.worktrees"
out="$(env HW_TASK=t HW_RUN=r HW_WORKDIR="$wts/pi-guard-test-wt" HW_PROJECT="$lane" OTHER_PROTECTED="$repo" \
  ENGRAM_PROJECT="$lane" HW_BRAIN_ROOT="$FX" \
  node --experimental-strip-types --no-warnings "$DRIVER" "$ADAPTER" product-executor 2>&1)" \
  || fail "a product-lane pi executor is mis-guarded ($lane): $out"
printf '%s\n' "$out" | while IFS= read -r l; do case "$l" in "ok - "*) pass "product lane: ${l#ok - }" ;; esac; done

# THE TWO GLOBAL BASH RULES UNDER PI: `kill -9 -1` is judged (the kill rule is the tree's copy), a missing Keychain hook refuses naming the file,
# a missing kill rule is a receipt row once.
hooks_run() { # <HOOK> <KILL> <fake HOME> <brain root> <adapter> — the driver's output
  env HOME="$3" HW_TASK=t HW_RUN=r HW_WORKDIR="$TMP/wd-$1-$2" HW_PROJECT=setup ENGRAM_PROJECT=brain HW_BRAIN_ROOT="$4" HOOK="$1" KILL="$2" \
    node --experimental-strip-types --no-warnings "$DRIVER" "$5" global-hooks 2>&1
}
hooks_pass() { printf '%s\n' "$1" | while IFS= read -r l; do case "$l" in "ok - "*) pass "$2: ${l#ok - }" ;; esac; done; }
HA="$TMP/home-nohook"; mkdir -p "$HA"
HB="$TMP/home-hook"; mkdir -p "$HB/.claude/hooks"
printf '%s\n' 'import json, sys' 'c = json.load(sys.stdin)["tool_input"]["command"]' \
  'if " -w" in c:' '    print("fake keychain refusal", file=sys.stderr); sys.exit(2)' > "$HB/.claude/hooks/block-keychain-secret-read.py"
out="$(hooks_run missing tree "$HA" "$ROOT" "$ADAPTER")" || fail "pi global rules (no Keychain hook, kill rule in the tree): $out"
hooks_pass "$out" "no Keychain hook, kill rule in the tree"
out="$(hooks_run present tree "$HB" "$ROOT" "$ADAPTER")" || fail "pi global rules (Keychain hook installed): $out"
hooks_pass "$out" "Keychain hook installed"
FX2="$TMP/fxbrain-nokill"; mkdir -p "$FX2/setup/guards"
cp "$ROOT"/setup/guards/deny_*.py "$FX2/setup/guards/"; cp "$ROOT/guards.json" "$ROOT/projects.json" "$FX2/"
out="$(hooks_run missing missing "$HA" "$FX2" "$ADAPTER")" || fail "pi global rules (no kill rule in the tree): $out"
hooks_pass "$out" "no kill rule in the tree"
mkdir -p "$TMP/mut/983-M01/setup/pi"; cp "$ROOT/setup/pi/hw-executor.ts" "$TMP/mut/983-M01/setup/pi/"
mutate_anchor 983-M01 "$TMP/mut/983-M01/setup/pi/hw-executor.ts" '  { name: "deny-blind-process-kill.py", script: KILL_GUARD, applies: /\b(?:pkill|killall|pgrep)\b/, whenMissing: "skip" },'
out="$(hooks_run missing tree "$HA" "$ROOT" "$TMP/mut/983-M01/setup/pi/hw-executor.ts")" && fail "983-M01 VACUOUS: the old kill prefilter passed the driver"
saw_mutant "983-M01 the kill rule is asked only for pkill/killall/pgrep" "$out" "not ok - \`kill -9 -1\` is judged under pi"
mkdir -p "$TMP/mut/983-M02/setup/pi"; cp "$ROOT/setup/pi/hw-executor.ts" "$TMP/mut/983-M02/setup/pi/"
mutate_anchor 983-M02 "$TMP/mut/983-M02/setup/pi/hw-executor.ts" '  if (!command.includes("sleep") && !command.includes("tail") && !command.includes("pgrep") && !/go\s+test/.test(command)) return null;'
out="$(hooks_run missing tree "$HA" "$ROOT" "$TMP/mut/983-M02/setup/pi/hw-executor.ts")" && fail "983-M02 VACUOUS: the old go-test prefilter passed the driver"
saw_mutant "983-M02 the sleep rule is asked only for \`go test\`" "$out" "not ok - \`go -C=core test\` reaches the sleep rule under pi"

# EVERY OTHER BASH HOOK THE CLAUDE SETTINGS DECLARE RUNS UNDER PI TOO (lane-vendor-gaps, audit G3): the user's settings.json declares the
# tree's Bitwarden, sd, PR-attribution and headless-Chrome guards plus stubs, the workdir's own settings one more. A `bw` stub on PATH
# proves the command is judged, never run.
# OLD (530f63ca4): pi asked only the Keychain, kill and sleep rules, so the vault-listing verb and the other three were ALLOWED.
HS="$TMP/home-settings"; WS="$TMP/wd-settings"; mkdir -p "$HS/.claude" "$WS/.claude" "$TMP/bwstub"
printf '#!/bin/sh\ntouch "%s/bw-ran"\n' "$TMP" > "$TMP/bwstub/bw"; chmod +x "$TMP/bwstub/bw"
printf '%s\n' 'import json, sys' 'c = json.load(sys.stdin)["tool_input"]["command"]' \
  'if "no-verdict" in c: sys.exit(1)' > "$TMP/stub-nv.py"
printf '%s\n' 'import sys' 'print("an async hook was run", file=sys.stderr); sys.exit(2)' > "$TMP/stub-async.py"
printf '%s\n' 'import json, os, sys' 'c = json.load(sys.stdin)["tool_input"]["command"]' \
  'if "lane-forbidden" in c and os.environ.get("CLAUDE_PROJECT_DIR") == sys.argv[1]:' '    print("lane stub refusal", file=sys.stderr); sys.exit(2)' > "$TMP/stub-lane.py"
jq -n --arg r "$ROOT" --arg nv "$TMP/stub-nv.py" --arg asy "$TMP/stub-async.py" '{hooks:{PreToolUse:((
    ["deny-bitwarden-secrets","deny-sd-shell-var","deny-headless-chrome-keychain","deny-pr-attribution"]
      | map({matcher:"Bash",hooks:[{type:"command",command:("/usr/bin/python3 " + $r + "/setup/guards/" + . + ".py")}]}))
    + [{matcher:"Bash|Read",hooks:[{type:"command",command:("python3 " + $nv)}]},
       {matcher:"AskUserQuestion",hooks:[{type:"command",command:"false"}]},
       {matcher:"Bash",hooks:[{type:"command",async:true,command:("python3 " + $asy)}]}])}}' > "$HS/.claude/settings.json"
jq -n --arg l "$TMP/stub-lane.py" --arg w "$WS" '{hooks:{PreToolUse:[{matcher:"Bash",hooks:[{type:"command",command:("python3 " + $l + " " + $w)}]}]}}' > "$WS/.claude/settings.json"
out="$(env HOME="$HS" PATH="$TMP/bwstub:$PATH" HW_TASK=t HW_RUN=r HW_WORKDIR="$WS" HW_PROJECT=setup ENGRAM_PROJECT=brain HW_BRAIN_ROOT="$ROOT" \
  ATTRIBUTION="Generated with Claude Code" node --experimental-strip-types --no-warnings "$DRIVER" "$ADAPTER" settings-hooks 2>&1)" \
  || fail "pi did not run the Claude settings' Bash hooks: $out"
hooks_pass "$out" "settings hooks"
[ ! -e "$TMP/bw-ran" ] || fail "the bw stub RAN: the guard must judge the command, never run it"
