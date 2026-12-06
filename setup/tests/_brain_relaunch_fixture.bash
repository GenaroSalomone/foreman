# A sourced library, not a subject; named .bash because setup/test-hw:191 lets only numbered .sh, _common.sh and _guard.sh through.
# Sourced by the relaunch subjects (804 829 891 892 894 143), after _common.sh. The leading underscore keeps the runner off it.
# The fake brain tree they all build, and the claude stub four of them share. The herdr stub is NOT here: each subject's differs.

# brain_relaunch_fixture <brain home>   sets BH, LANE_DIR and BIN_BRAIN. BRAIN_SOURCE runs the subject against another bin/brain.
brain_relaunch_fixture() {
  BH="$1"
  mkdir -p "$BH/bin" "$BH/setup" "$TMP/stub" "$TMP/state"
  cp "${BRAIN_SOURCE:-$ROOT/bin/brain}" "$BH/bin/brain"
  cp "$ROOT/bin/engram-label-proxy" "$ROOT/bin/project-spaces.sh" "$ROOT/bin/runenv" "$BH/bin/"
  cp "$ROOT/projects.json" "$BH/"
  chmod +x "$BH/bin/brain"
  printf '# setup brainer\n' > "$BH/setup/CLAUDE.md"
  LANE_DIR="$BH/setup"
  BIN_BRAIN="$BH/bin/brain"
}

# brain_claude_stub   writes $TMP/stub/claude (a version answer, nothing else); the caller chmods it with its other stubs.
brain_claude_stub() {
  cat > "$TMP/stub/claude" <<'STUB'
#!/usr/bin/env bash
[ "${1:-}" = --version ] && { printf '2.1.291 (Claude Code)\n'; exit 0; }
exit 0
STUB
}
