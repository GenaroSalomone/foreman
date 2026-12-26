#!/usr/bin/env bash
# A CI HOST'S LENIENCY DOES NOT LEAK INTO A SUBJECT: _common.sh unsets CI and
# GITHUB_ACTIONS, so whatever a subject runs judges its fixtures on the budgets
# it wrote, on a laptop and on a runner alike (brief ci-publica-verde,
# 2026-09-30).
#
#     bash setup/tests/391-en-ci-el-fast-gate-no-juzga-el-reloj.sh
#
# SUBJECT_SETUP runs the claim against another setup/ (its _common.sh), for the
# old/new evidence.
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

SUB="${SUBJECT_SETUP:-$ROOT/setup}"

# ── E: the subject's environment carries no CI leniency ─────────────────────
got="$(env CI=true GITHUB_ACTIONS=true bash -c '. "$1"; printf "%s|%s" "${CI-unset}" "${GITHUB_ACTIONS-unset}"' _ "$SUB/tests/_common.sh")"
[ "$got" = "unset|unset" ] || fail "E01: CI/GITHUB_ACTIONS survive _common.sh ($got): a nested runner in a subject would judge its fixtures leniently on a CI host"
pass "E01: under _common.sh a subject sees neither CI nor GITHUB_ACTIONS"
