# project-spaces.sh — the ONE table mapping a project to its herdr workspace.
#
# WHY THIS FILE EXISTS. `bin/brain` labelled its workspace `brain:<proj>` and
# `bin/hw --tab` labelled its own `hw:<project>`, so a project had two workspaces
# and neither meant "the project". Making them agree needs one table, in one
# place: two copies of a mapping is the drift that produced most of 2026-08-24's
# frictions, where a rule corrected in one file stayed wrong in another.
#
# Sourced by install.sh, scripts/init.sh, shell/hw-restore-env.zsh and (for one diagnostic) hw-core brain. The invokers (Go)
# read the lane table themselves (core/invokers/lanetable.go) and do not source it.
#
# One space per project, one tab per agent:
#
#   lane-a                brainer · <task> · <task>
#   lane-b                brainer · <task>
#   lane-c                brainer · <task> · <task>

# ── the lane table itself: brain/projects.json ──────────────────────────────
#
# EVERY PER-LANE VALUE BELOW COMES FROM ONE FILE. Until the second stage of the
# harness opening (setup/decisions.md, «El harness va hacia reusable…»), each
# function in this file was a `case` with one arm per lane, and so were a dozen
# more in bin/hw and bin/brain; adding a lane meant finding every one. The
# values now live in `projects.json` at the brain root, and this is its only
# reader: lane_config_load turns it into shell variables once per process, and
# lane_get / lane_path read them back. A lane added there reaches every
# function here without an edit in bin/.
#
# WHY SHELL VARIABLES AND NOT A hw-core CALL PER LOOKUP. bin/hw asked these questions
# dozens of times per dispatch, from bash 3.2 (no associative arrays) and from
# zsh (shell/hw-restore-env.zsh sources this file). One `hw-core json lane-env` pass that prints
# `_LC_<lane>__<field>='value'` assignments, eval'd once, answers both without a
# second dialect.
#
# WHAT IS CHECKED AT LOAD, because eval'ing a file demands it: lane names and
# aliases are lowercase words (they become parts of variable names), a
# checkout_var is an upper-case identifier, every value is emitted through
# @sh quoting, and an alias may not shadow a lane or another alias. A
# file that fails any of these loads NOTHING, and the caller decides whether
# that is fatal (bin/hw and bin/brain die; the invokers keep their fallback).
#
# PATHS: a leading `~` is $HOME, resolved here. `{brain}`, `{checkout}`,
# `{work}`, `{lane}` and `{task}` are resolved per call, because BRAIN, WORK and
# the checkout variables can be set by the caller (bin/hw reads BRAIN live, as
# its old literal did), and a task name is only known per call.
#
# HW_PROJECTS_JSON names another table file, for a test or a second checkout
# that has to read a table other than its root's; the brain root itself is
# still $1.
# _hw_json <root> <op> … — `hw-core json` (core/json_verb.go), the one reader of JSON this file has: HW_CORE, else <root>/bin/hw-core,
# else <root>/core/dist/<os>-<arch>/hw-core (what bin/hw looks for). No hw-core is exit 127, and the caller says what it could not read.
_hw_json() {
  local _r="$1" _c="${HW_CORE:-}" _o _a; shift
  [ -x "$_c" ] || _c="$_r/bin/hw-core"
  if [ ! -x "$_c" ]; then
    case "$(uname -s)" in Darwin) _o=darwin ;; *) _o=linux ;; esac; case "$(uname -m)" in x86_64) _a=amd64 ;; *) _a=arm64 ;; esac
    _c="$_r/core/dist/$_o-$_a/hw-core"
  fi
  [ -x "$_c" ] || return 127
  "$_c" json "$@"
}
lane_config_load() {  # $1 = brain root; reads $1/projects.json
  local _lc_root="$1" _lc_file="${HW_PROJECTS_JSON:-$1/projects.json}" _lc_out
  [ -r "$_lc_file" ] || { printf 'lane table: cannot read %s\n' "$_lc_file" >&2; return 1; }
  # a table that does not load: lane-env says why, and ends with the line `lane table: … (nothing was loaded)`
  _lc_out="$(_hw_json "$_lc_root" lane-env "$_lc_root")" || { [ $? -ne 127 ] || printf 'lane table: hw-core is not built, so %s cannot be read (setup/build-core --native)\n' "$_lc_file" >&2; return 1; }
  eval "$_lc_out"
  : "${WORK:=$_LC_WORK_DEFAULT}"
  # The person this harness answers to, as the messages name them: an
  # executor is told to leave a decision to them, a brainer to ask them.
  # `operator` in projects.json; "the operator" when the table names no one.
  : "${HW_OPERATOR:=$_LC_OPERATOR_DEFAULT}"
  # How long `hw reap` keeps the artifacts of a task that reported, and its
  # backups (`retention` in projects.json); 0 disables that window. An env
  # override set before sourcing wins, like WORK.
  : "${HW_ARTIFACT_RETENTION_DAYS:=$_LC_RETENTION_ARTIFACT_DAYS}"
  : "${HW_BACKUP_RETENTION_DAYS:=$_LC_RETENTION_BACKUP_DAYS}"
  # `hw reap` frees .next/.turbo of a kept worktree idle this long.
  : "${HW_BUILD_OUTPUT_DAYS:=$_LC_RETENTION_BUILD_DAYS}"
  # The checkout variables a lane names keep their old spelling (each lane's
  # checkout_var, <LANE>_MAIN) because callers and tests set them to redirect a lane, and
  # `:=`-style: an override set before sourcing wins.
  # A `read` loop over the newline list, not `for x in $HW_LANES`: zsh does
  # not word-split an unquoted scalar.
  local _lc_lane _lc_var _lc_val
  while IFS= read -r _lc_lane; do
    [ -n "$_lc_lane" ] || continue
    _lc_var="$(lane_get "$_lc_lane" checkout_var)"
    [ -n "$_lc_var" ] || continue
    eval "_lc_val=\"\${$_lc_var:-}\""
    [ -n "$_lc_val" ] || eval "$_lc_var=\"\$(_lane_expand \"\$(lane_get \"\$_lc_lane\" checkout)\")\""
  done <<EOF
$HW_LANES_SURVEY
EOF
  ALL_KNOWN_PROJECTS="$HW_LANES_SURVEY"
  HW_LANE_TABLE="$_lc_file"
}

# Is $1 a lane the table knows? The charset check is not decoration: the name
# becomes part of a variable name in lane_get's eval.
lane_known() {
  case "$1" in ''|*[!a-z0-9-]*) return 1 ;; esac
  case " ${HW_LANES:-} " in *" $1 "*) return 0 ;; esac
  return 1
}

# lane_get <lane> <field> — the raw value, or nothing. Never fails loudly: an
# unknown lane or field prints nothing and returns 1, so callers keep choosing
# their own default exactly as the old `*)` arms did.
lane_get() {
  lane_known "$1" || return 1
  case "$2" in ''|*[!a-z_]*) return 1 ;; esac
  eval "printf '%s' \"\${_LC_${1//-/_}__$2-}\""
}

# The lane's checkout directory: its checkout_var's current value when it has
# one (so an override is honoured), the table's otherwise. Empty for a lane with
# no checkout.
lane_checkout() {
  local _var _val
  _var="$(lane_get "$1" checkout_var)" || return 0
  if [ -n "$_var" ]; then eval "_val=\"\${$_var:-}\""; printf '%s' "$_val"
  else _lane_expand "$(lane_get "$1" checkout)"; fi
}

# The `{brain}` token, resolved against the caller's BRAIN — empty when the
# caller has none, exactly as bin/hw's old `${BRAIN:-}` was.
_lane_expand() {
  local _t="$1" _k='{brain}'
  case "$_t" in *"$_k"*) _t="${_t//$_k/${BRAIN:-}}" ;; esac
  printf '%s' "$_t"
}

# lane_path <lane> <field> [task] — a path template with every token resolved.
lane_path() {
  local _t _k
  _t="$(lane_get "$1" "$2")" || return 0
  [ -n "$_t" ] || return 0
  _k='{checkout}'; case "$_t" in *"$_k"*) _t="${_t//$_k/$(lane_checkout "$1")}" ;; esac
  _k='{work}';     _t="${_t//$_k/${WORK:-}}"
  _k='{lane}';     _t="${_t//$_k/$1}"
  _k='{task}';     _t="${_t//$_k/${3:-}}"
  _lane_expand "$_t"
}

# lane_alias <hw|brain> <word> — the lane an alias names, or nothing.
lane_alias() {
  case "$2" in ''|*[!a-z0-9-]*) return 1 ;; esac
  case "$1" in hw|brain) ;; *) return 1 ;; esac
  local _v="_LA_$1__${2//-/_}"
  eval "printf '%s' \"\${$_v-}\""
}

# lane_build_hook <lane> — the file that builds a task's worktree for that lane,
# or nothing when the lane names none. Relative to the table's own directory,
# so a second checkout's table points at its own hooks.
lane_build_hook() {
  local _b
  _b="$(lane_get "$1" build)" || return 0
  [ -n "$_b" ] || return 0
  case "$_b" in /*) printf '%s' "$_b" ;; *) printf '%s/%s' "$(dirname "${HW_LANE_TABLE:-.}")" "$_b" ;; esac
}

# The command that OWNS the capability-parity check for an account.
#
# ~/.local/bin/claude-personal already refuses to launch when `skills/` count or
# `enabledPlugins` differ from the default account (setup/decisions.md,
# 2026-09-09). Re-implementing that here would be a second copy of a check whose
# whole value is that it is one — so hw and brain DELEGATE to it, and an account
# whose verifier is not on PATH is refused rather than launched unverified.
account_verifier() {
  case "$1" in
    default)  printf '' ;;
    personal) printf 'claude-personal' ;;
    *) return 1 ;;
  esac
}

# account_verify <account> — 0 verified (or nothing to verify), 1 refused.
# The diagnosis goes to stderr; the caller decides whether that is fatal.
account_verify() {
  local acct="$1" verifier
  verifier="$(account_verifier "$acct")" || {
    printf 'unknown account: %s (known: default, personal)\n' "$acct" >&2
    return 1
  }
  [ -n "$verifier" ] || return 0
  command -v "$verifier" >/dev/null 2>&1 || {
    printf 'account %s is verified by `%s`, which is not on PATH — so capability parity cannot be established and the account is refused.\n' \
      "$acct" "$verifier" >&2
    return 1
  }
  # THE VERIFIER'S STDOUT GOES TO STDERR, and this is not cosmetic. `claude-personal
  # --check` prints the config dir it verified; a caller that builds a value on
  # stdout — bin/brain's `brain_account_env`, whose whole output is one
  # `CLAUDE_CONFIG_DIR=...` flag — would otherwise splice that line into the
  # flag it hands herdr. Measured while driving the function directly: the flag
  # came back as "ok<newline>CLAUDE_CONFIG_DIR=…". The diagnosis stays visible
  # either way, and hw captures it with 2>&1 for its refusal text.
  "$verifier" --check >&2
}

# ── the roots a lane's work lives under ─────────────────────────────────────
#
# THE ONLY DEFINITION OF THESE THREE. They lived in `bin/hw` until 2026-09-14,
# when `bin/brain` grew a second reader of them; leaving hw's copy in place and
# adding a fallback here would have been two literals nobody keeps in sync, which
# is the exact drift this file was created to stop. hw now gets them from here.
#
# `:=` rather than `=` so a caller can still override one deliberately before
# sourcing; nothing in the tree does today.
#
# Lowercase `projects` is the CANONICAL on-disk name (APFS is case-insensitive,
# so `Projects` also resolves — which is how the wrong case survived unnoticed).
# It matters because herdr canonicalizes a pane's cwd and Python's os.getcwd()
# returns the true case, so a path spelled `Projects` here never matches the cwd
# a restored pane actually reports. That silently killed a product lane's worktree root
# for both the shell snippet and the invokers.
# WORK and the per-lane checkout variables (each lane's checkout_var,
# e.g. <LANE>_MAIN) are set by lane_config_load from projects.json,
# `:=`-style, so a caller's override made before loading still wins.

# The directories a lane's task work directories sit in. Some lanes
# put a task's worktree under the product checkout's
# `.worktrees`, and every lane also has a plain work directory; both are real and
# both hold `.hw` run records, so both are listed. Space separated, for a `for`.
lane_work_bases() {
  lane_known "$1" || return 1
  local root
  root="$(lane_path "$1" worktree_root)"
  if [ -z "$root" ] || [ "$root" = "$WORK/$1" ]; then printf '%s/%s' "$WORK" "$1"
  else printf '%s %s/%s' "$root" "$WORK" "$1"; fi
}

# Every lane projects.json knows, one per line, in its survey order.
#
# Newline-separated, not space-separated, and that is load-bearing: a bare
# `for x in $VAR` word-splits an unquoted scalar in bash but NOT in zsh (no
# SH_WORD_SPLIT by default), and shell/hw-restore-env.zsh sources this file
# directly into a real interactive zsh. Every reader below walks it with a
# `read` loop, which splits on IFS explicitly in both shells, so one literal
# drives bash and zsh callers without a second dialect of the same list.
ALL_KNOWN_PROJECTS=""  # filled from projects.json's survey order by lane_config_load

# The union of every known project's lane_work_bases(), one path per line, in
# project order, EXCLUDING anything already under $WORK — a caller that also
# lists $WORK itself as a blanket root (both callers below do) would otherwise
# get $WORK/<proj> duplicated as a nested root, which is harmless but noisy.
# What is left, after that filter, is exactly "the roots outside $WORK": one
# per repo-backed lane's own `.worktrees`.
#
# THE SINGLE SOURCE for the invoker return-channel's non-$WORK roots. Until
# 2026-09-15, the invokers' INVOKER_ENV_ROOTS (then in bash) and
# shell/hw-restore-env.zsh's `roots` array were two hand-typed copies of
# "$WORK plus the repo-backed lane roots" — and a third, unrelated copy lived
# in bin/hw's `_next_autoclosed_run_for_pane`. None of the three had been
# updated for the newer lanes, which is why their executors'
# `done-invoker` walked up from
# ~/projects/<lane>/.worktrees/<task>/.hw/<run>/env, matched no listed root,
# and died with `no HW_INVOKER_PANE` despite the env file sitting right there
# (setup/briefs/el-canal-alcanza-cada-worktree.md). A lane that gets one
# `lane_work_bases()` arm and one line in ALL_KNOWN_PROJECTS now reaches every
# caller of this function without a second hand-edit anywhere.
#
# Skips a project lane_work_bases() refuses rather than failing the whole
# union — callers still keep their own hardcoded fallback for when sourcing or
# calling this fails outright, so a broken derivation never takes the invoker
# channel down with it.
all_lane_worktree_roots() {
  local proj bases base
  while IFS= read -r proj; do
    [ -n "$proj" ] || continue
    bases="$(lane_work_bases "$proj" 2>/dev/null)" || continue
    bases="$(printf '%s' "$bases" | tr ' ' '\n')"
    while IFS= read -r base; do
      [ -n "$base" ] || continue
      case "$base" in
        "$WORK"/*) continue ;;
      esac
      printf '%s\n' "$base"
    done <<EOF
$bases
EOF
  done <<EOF
$ALL_KNOWN_PROJECTS
EOF
}

# ── Claude Code's first run, in an account nobody has used yet ──────────────
#
# MEASURED 2026-09-24 on a new macOS user: the installer, the guard, `brain` and
# a probe executor all worked, and each of them first stopped on a screen Claude
# Code shows ONCE per account — the welcome, the folder-trust question, the
# Bypass Permissions warning, the fullscreen-renderer offer. None of them says
# anything to the process that launched it; the pane just never becomes ready.
# So what those screens are, and how to tell one from another, is stated once
# here for install.sh, bin/brain and bin/hw.
#
# TWO OF THEM ARE THE PERSON'S, AND NOTHING HERE ANSWERS THEM. The login (it
# comes inside the welcome) and accepting the Bypass Permissions warning are a
# human's to give. These functions report them, with the command that clears
# them; they never write `bypassPermissionsModeAccepted`,
# `skipDangerousModePermissionPrompt` or `hasCompletedOnboarding`.

# ── permissions: skip (recommended) or ask ────────────────────────────────────
# Whether the agents hw and brain launch run with their permission prompts
# skipped. `skip` is the recommended default and what every earlier version did;
# `ask` leaves each vendor's own prompts on. ONE resolver for hw, brain and
# install.sh, so the three cannot disagree. Precedence, highest first:
#   1. the caller's flag value (`hw --permissions`, `install.sh --permissions`)
#   2. HW_PERMISSIONS in the environment
#   3. the machine file ($XDG_CONFIG_HOME/hw/permissions, one word: ask|skip)
#   4. the default, skip
# An unreadable or invalid machine file is NOT silently skip: it is reported.
hw_permissions_file() { printf '%s/hw/permissions' "${XDG_CONFIG_HOME:-$HOME/.config}"; }

# hw_permissions_resolve [<flag value>] — sets PERMISSIONS (ask|skip) and
# PERMISSIONS_SRC (where it came from). Returns 1, with PERMISSIONS_ERR set, when
# the value that won is neither ask nor skip.
hw_permissions_resolve() {
  local v="${1:-}" src="" f; PERMISSIONS_ERR=""
  f="$(hw_permissions_file)"
  if [ -n "$v" ]; then src="chosen (--permissions)"
  elif [ -n "${HW_PERMISSIONS:-}" ]; then v="$HW_PERMISSIONS"; src="HW_PERMISSIONS"
  elif [ -f "$f" ]; then v="$(tr -d '[:space:]' < "$f" 2>/dev/null || true)"; src="machine config $f"
  else v=skip; src="default (recommended)"; fi
  case "$v" in
    ask|skip) PERMISSIONS="$v"; PERMISSIONS_SRC="$src"; return 0 ;;
  esac
  PERMISSIONS=skip; PERMISSIONS_SRC="$src"
  PERMISSIONS_ERR="permissions must be ask or skip (got: '$v', from $src)"
  return 1
}

# The account's global config file. CLAUDE_CONFIG_DIR moves it inside that
# directory; without it Claude Code reads the legacy ~/.claude.json.
claude_account_json() {  # $1 = account config dir, empty for the default account
  if [ -n "${1:-}" ]; then printf '%s/.claude.json' "$1"; else printf '%s/.claude.json' "$HOME"; fi
}

# claude_first_run_pending [<config dir>] — one word per line for each once-per-
# account step still ahead: `onboarding` (the welcome, login included, never
# completed — `claude auth login` alone does not complete it) and `bypass` (the
# Bypass Permissions warning never accepted). Accepted means the account's
# `bypassPermissionsModeAccepted`, or `skipDangerousModePermissionPrompt` in
# its user settings, which is where accepting the warning records it today.
# Prints nothing when both are done.
claude_first_run_pending() {
  CLAUDE_FR_JSON="$(claude_account_json "${1:-}")" \
  CLAUDE_FR_SETTINGS="${1:-$HOME/.claude}/settings.json" python3 -c '
import json, os
def load(p):
    try:
        with open(p) as f:
            d = json.load(f)
        return d if isinstance(d, dict) else {}
    except Exception:
        return {}
g = load(os.environ["CLAUDE_FR_JSON"])
s = load(os.environ["CLAUDE_FR_SETTINGS"])
if g.get("hasCompletedOnboarding") is not True:
    print("onboarding")
if g.get("bypassPermissionsModeAccepted") is not True and s.get("skipDangerousModePermissionPrompt") is not True:
    print("bypass")
' 2>/dev/null || printf 'onboarding\nbypass\n'
}

# The ONE command that clears both steps, for a person to run in a terminal.
claude_first_run_command() {  # $1 = account config dir, empty for the default
  if [ -n "${1:-}" ]; then
    printf 'CLAUDE_CONFIG_DIR=%s claude --dangerously-skip-permissions' "$1"
  else
    printf 'claude --dangerously-skip-permissions'
  fi
}

# claude_startup_dialog — stdin is what a Claude Code pane shows; prints the
# first-run screen it is sitting on, or nothing. Matched on the dialog's own
# title text, as Claude Code 2.1.281 prints it.
claude_startup_dialog() {
  local screen
  screen="$(cat)"
  case "$screen" in
    *"Try the new fullscreen renderer?"*)                  printf 'fullscreen-offer' ;;
    *"running in Bypass Permissions mode"*)                printf 'bypass' ;;
    *"Is this a project you created or one you trust"*)    printf 'trust' ;;
    *"Choose the text style"*|*"Select login method"*)     printf 'onboarding' ;;
  esac
}
