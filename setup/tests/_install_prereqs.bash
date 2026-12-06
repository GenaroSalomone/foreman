# A sourced library, not a subject; named .bash because setup/test-hw:191 lets only numbered .sh, _common.sh and _guard.sh through.
# Sourced by the install subjects (480 481 561 572 680), after _common.sh. The leading underscore keeps the runner off it.
# The prerequisites install.sh checks, as stubs. PATH is each subject's own: it differs.

# install_prereq_stubs   writes $STUBS (= $TMP/prereq-bin) with a herdr and a claude that satisfy install.sh's checks.
install_prereq_stubs() {
  STUBS="$TMP/prereq-bin"; mkdir -p "$STUBS"
  cat > "$STUBS/herdr" <<'STUB'
#!/usr/bin/env bash
[ "$1 $2" = "integration status" ] && { echo "claude: current (x)"; exit 0; }
exit 0
STUB
  cat > "$STUBS/claude" <<'STUB'
#!/usr/bin/env bash
[ "$1 $2" = "auth status" ] && echo '{"loggedIn":true}'
exit 0
STUB
  chmod +x "$STUBS/herdr" "$STUBS/claude"
}

# install_prereq_home   a HOME that has onboarded Claude Code and has a git identity.
install_prereq_home() {
  printf '{"hasCompletedOnboarding":true}' > "$HOME/.claude.json"
  mkdir -p "$HOME/.claude"; printf '{"skipDangerousModePermissionPrompt":true}' > "$HOME/.claude/settings.json"
  git config --global user.email t@t; git config --global user.name t
}
