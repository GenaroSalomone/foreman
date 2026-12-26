#!/usr/bin/env bash
# install-hooks.sh — put this repo's git hooks in .git/hooks: a shim of `foreman-dev hooks`, which writes the pre-commit,
# pre-push and commit-msg stubs and configures the test-budgets merge driver. The stubs run a binary built from main.
#
#   setup/install/install-hooks.sh            install (or repair)
#   setup/install/install-hooks.sh --check    say what is wrong; change nothing
set -euo pipefail
here="$(cd -P "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
case "${1:-}" in
  "") verb=install ;;
  --check) verb=check ;;
  *) echo "usage: install-hooks.sh [--check]" >&2; exit 2 ;;
esac
unset ${!GIT_@}
. "$here/../runner-shim.sh"
cd "$here/../.."
runner_exec "$here/../install-hooks" hooks "$verb"
