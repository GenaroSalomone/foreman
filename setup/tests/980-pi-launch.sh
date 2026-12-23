#!/usr/bin/env bash
# pi is an hw vendor: `--agent pi` launches with the opencode-go roster by kind,
# none-mode only, its extension set explicit, and the account NOT APPLIED.
# setup/briefs/pi-vendor-v1.md, piece 1. OLD (main before this branch) dies
# with an unknown-agent refusal; NEW reaches the manifest.
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"
pin_setup_work_profile
pin_pi_go_roster  # these subjects assert the go (paid) roster; projects.json selects free

SOURCE="${HW_SOURCE:-$ROOT/bin/hw}"
launch() {  # <task> <extra args...>
  local t="$1"; shift
  env -u HW_INVOKER_PANE -u HW_CHAINING_ENABLED "$SOURCE" setup "$t" --agent pi "$@" --no-report --dry-run=full 2>&1 || true
}
brief() {  # <kind> -> path of a brief declaring it
  local f="$TMP/pi-$1.md"
  printf -- '---\nnext: none\nkind: %s\nbase: main\nrequested_by: test\nsimplest: as ordered\nasked: build\n---\n\n# pi %s\n\nbody\n' "$1" "$1" > "$f"
  printf '%s' "$f"
}

out="$(launch pi-none --brief "$HW_TEST_BRIEF" --model opencode-go/deepseek-v4.1-flash)"
case "$out" in *"dry run — nothing created"*) pass "--agent pi reaches the dry-run manifest" ;; *) fail "--agent pi was not accepted: $out" ;; esac
case "$out" in *"--agent must be"*) fail "--agent pi refused as an unknown vendor: $out" ;; esac
case "$out" in *"--model opencode-go/deepseek-v4.1-flash"*) pass "the pi model rides as --model provider/id" ;; *) fail "no --model provider/id in the agent args: $out" ;; esac
case "$out" in *"-ne -na -e builtin:mcp"*"setup/pi/hw-executor.ts"*) pass "pi launches with an explicit extension set ending in hw's adapter" ;; *) fail "pi's extension set is missing: $out" ;; esac
case "$out" in *"setup/pi/hw-executor.ts --exclude-tools mcp__engram__* -ns"*) pass "the raw engram server's tools are excluded at launch (--exclude-tools mcp__engram__*), after the extension set and before the skills" ;; *) fail "no --exclude-tools mcp__engram__* in pi's launch: $out" ;; esac
case "$out" in *"hw_engram"*) pass "the manifest names the engram proxy as the pi extension's hw_engram" ;; *) fail "no hw_engram proxy line: $out" ;; esac
case "$out" in *"pi has no permission prompts"*) pass "the permissions line says pi has none" ;; *) fail "permissions line wrong for pi: $out" ;; esac

out="$(launch pi-bare --brief "$HW_TEST_BRIEF" --model deepseek-v4-pro)"
case "$out" in *"pi needs provider/model"*) pass "a bare pi model id is refused with the provider/model form" ;; *) fail "bare pi model not refused: $out" ;; esac

out="$(launch pi-ask --brief "$HW_TEST_BRIEF" --model opencode-go/glm-5.3 --permissions ask)"
case "$out" in *"--permissions ask cannot be honoured on pi"*) pass "--permissions ask is refused on pi" ;; *) fail "pi ask not refused: $out" ;; esac

for row in "build opencode-go/deepseek-v4.1-flash" "design opencode-go/deepseek-v4.1-flash" "audit opencode-go/deepseek-v4.1-flash" \
           "review opencode-go/glm-5.3-flash" "explore opencode-go/deepseek-v4.1-flash"; do
  k="${row%% *}"; m="${row#* }"
  out="$(launch "pi-roster-$k" --brief "$(brief "$k")")"
  case "$out" in
    *"--model $m "*|*"--model $m"$'\n'*) pass "kind $k with no --model defaults to $m" ;;
    *) fail "kind $k did not default to $m: $out" ;;
  esac
done

out="$(launch pi-account --brief "$HW_TEST_BRIEF" --model opencode-go/deepseek-v4.1-flash)"
case "$out" in *"NOT APPLIED"*) pass "the account reaches Claude Code only: pi's manifest says NOT APPLIED" ;; *) fail "no NOT APPLIED for pi's account: $out" ;; esac

# THINKING BY KIND (the operator, 2026-10-11; the brainer's roster ruling): explore off, every other kind low, never high by default;
# else medium; --effort overrides; the manifest says it is a default.
for row in "build low" "design low" "audit low" "review low" "explore off"; do
  k="${row%% *}"; e="${row#* }"
  out="$(launch "pi-think-$k" --brief "$(brief "$k")")"
  case "$out" in *"--thinking $e"*) pass "kind $k thinks at $e by default" ;; *) fail "kind $k did not default to --thinking $e: $out" ;; esac
  case "$out" in *"effort=$e  (default; pi roster, kind $k)"*) pass "the manifest shows kind $k's thinking as a pi-roster default" ;; *) fail "manifest effort line for kind $k: $out" ;; esac
done
out="$(launch pi-think-flag --brief "$(brief explore)" --effort minimal)"
case "$out" in *"--thinking minimal"*) pass "--effort overrides the roster's thinking" ;; *) fail "--effort minimal did not reach pi: $out" ;; esac
out="$(launch pi-think-bad --brief "$HW_TEST_BRIEF" --model opencode-go/glm-5.3 --effort ultra)"
case "$out" in *"pi --effort must be one of: off minimal"*) pass "an effort pi does not know is refused" ;; *) fail "pi accepted --effort ultra: $out" ;; esac

# ── the free roster (projects.json pi_roster = free): the free pair, the roster named, and the testing-only warning ──
table_mutant "$TMP/pi-free-roster.json" 't["pi_roster"] = "free"'
# the free roster's pi needs NVIDIA_API_KEY and OPENROUTER_API_KEY from `hw secret run`, which only the herdr-core route can put in front of it
tout="$(HW_PROJECTS_JSON="$TMP/pi-free-roster.json" launch pi-freetui --brief "$(brief build)")"
case "$tout" in *"a herdr TUI pane starts pi itself, so the key cannot reach it"*) pass "free roster: a herdr TUI pane is refused, the key cannot reach it" ;; *) fail "free roster not refused off the app: $tout" ;; esac
# hw names pi by absolute path under the wrapper (the terminal's PATH may lack npm's directory): a pi on PATH is that path, none is refused
mkdir -p "$TMP/pibin"; printf '#!/bin/sh\n' > "$TMP/pibin/pi"; chmod +x "$TMP/pibin/pi"
nout="$(HC_TERMINAL_ID=t7 HOME="$TMP/nohome" PATH="/usr/bin:/bin:/usr/local/bin:$(dirname "$SOURCE"):$(dirname "$(command -v herdr)")" HW_PROJECTS_JSON="$TMP/pi-free-roster.json" launch pi-freenopi --brief "$(brief build)")"
case "$nout" in *"neither on the PATH hw runs with nor at ~/.npm-global/bin/pi"*) pass "free roster: a pi hw cannot find is refused, naming pi" ;; *) fail "free roster with no pi not refused: $nout" ;; esac
fout="$(HC_TERMINAL_ID=t7 PATH="$TMP/pibin:$PATH" HW_PROJECTS_JSON="$TMP/pi-free-roster.json" launch pi-freecheck --brief "$(brief build)")"
case "$fout" in *"model=nvidia/nvidia/nemotron-3-ultra-550b-a55b "*) pass "free roster: a build defaults to nemotron-3-ultra on NVIDIA" ;; *) fail "free roster build model: $fout" ;; esac
case "$fout" in *"pi key       nvidia-api-key, openrouter-api-key"*"hw secret run nvidia-api-key --as NVIDIA_API_KEY --item openrouter-api-key --as OPENROUTER_API_KEY -- $TMP/pibin/pi"*) pass "free roster: the dry run shows the key's resolver and pi's absolute path (the item, never a value)" ;; *) fail "no pi key line under free: $fout" ;; esac
case "$fout" in *"pi roster    free"*) pass "free roster: the dry run names the active roster" ;; *) fail "free roster not named: $fout" ;; esac
case "$fout" in *"pi runs on free models for testing only"*) pass "free roster: a real dispatch is warned that pi is for testing only" ;; *) fail "no testing-only warning under free: $fout" ;; esac
gout="$(HW_PROJECTS_JSON="$TMP/pi-go-roster.json" launch pi-gocheck --brief "$(brief build)")"
case "$gout" in *"pi key  "*) fail "go roster printed a pi key line" ;; *) pass "go roster: no pi key line" ;; esac
case "$gout" in *"for testing only"*) fail "go roster printed the testing-only warning: $gout" ;; *) pass "go roster: no testing-only warning" ;; esac

# ── the shell reader of projects.json accepts pi_roster (go|free) and refuses any other word ──
table_mutant "$TMP/pi-bad-roster.json" 't["pi_roster"] = "paid"'
for pair in "free:$TMP/pi-free-roster.json:0" "go:$TMP/pi-go-roster.json:0" "paid:$TMP/pi-bad-roster.json:1"; do
  nm="${pair%%:*}"; rest="${pair#*:}"; f="${rest%:*}"; want="${rest##*:}"
  rc=0; ( . "$ROOT/bin/project-spaces.sh"; HW_PROJECTS_JSON="$f" lane_config_load "$HW_BRAIN_ROOT" >/dev/null 2>&1 ) || rc=1
  [ "$rc" = "$want" ] && pass "lane_config_load: pi_roster=$nm -> rc $want" || fail "lane_config_load: pi_roster=$nm gave rc $rc, want $want"
done
