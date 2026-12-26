# hw-restore-env.zsh — restore executor identity and brainer settings after a herdr crash. Sourced from ~/.zshrc by one
# guarded line, so it runs in every terminal: herdr keeps no pane environment and replays `claude --resume <id>` into a
# fresh login shell. The rules (roots, owner and mode, HW_*/ENGRAM_* only, never over a set variable, silent) are
# core/invokers/restore_env.go's; this file only finds a `.hw` above and asks the binary, by its fixed path.
typeset -g _hw_brain=${${(%):-%x}:A:h:h}
() {
  local core=$_hw_brain/core/dist/native/hw-core d=$PWD; local -i i
  for ((i = 0; i < 12; i++)); do
    [[ -d $d/.hw && -x $core ]] && { eval "$($core restore-env $_hw_brain 2>/dev/null)"; return }
    [[ $d == / || $d == $HOME ]] && return
    d=${d:h}
  done
}
# Herdr's integration records the session id, not the brainer's flags: a bare cold replay gets them back.
[[ ${HERDR_ENV:-} == 1 && -n ${HERDR_PANE_ID:-} ]] && function claude {
  local core=$_hw_brain/core/dist/native/hw-core
  if [[ -x $core ]]; then $core restore-env $_hw_brain claude "$@"; else command claude "$@"; fi
}
return 0
