#!/usr/bin/env bash
# install.sh — build a brain of your own, in one command (`install.sh --help` lists everything):
#
#   ./install.sh --brain ~/brain --lane myapp --repo ~/code/myapp
#   curl -fsSL https://raw.githubusercontent.com/GenaroSalomone/foreman/main/install.sh | bash -s -- --brain ~/brain
#
# This file only gets the release and its hw-core, then hands over to `hw-core setup` (core/internal/setup), which
# does the install. Everything is in main, called on the last line, so bash has read the whole file (and the pipe)
# before any of it runs.
set -euo pipefail

die() { printf 'install: %s\n' "$*" >&2; exit 1; }
sha() { shasum -a 256 "$@" 2>/dev/null || sha256sum "$@"; }
# read here: inside a function, bash 5 names the shell itself when the script came through a pipe
SELF="${BASH_SOURCE[0]:-}"

# Piped: fetch the LAST PUBLISHED TAG (never main) and run ITS install.sh. FOREMAN_REPO overrides the repository URL.
piped() {
  local repo="${FOREMAN_REPO:-https://github.com/GenaroSalomone/foreman}" need refs tags tag want="" prev="" a
  for need in git curl; do
    # git must RUN: without Apple's Command Line Tools /usr/bin/git is a shim that exits 1
    { type -P "$need" >/dev/null 2>&1 && { [ "$need" != git ] || git --version >/dev/null 2>&1; }; } || die "$need is required to fetch foreman and was not found on PATH"
  done
  refs="$(git ls-remote --tags --refs "$repo" 'v*' 2>/dev/null)" || die "cannot list the tags of $repo (no network? a checkout installs without it: ./install.sh, which builds hw-core with Go 1.22 or newer)"
  tags="$(printf '%s\n' "$refs" | sed -n 's|.*refs/tags/||p')"
  # a release tag is vMAJOR.MINOR.PATCH; a pre-release is only taken when no release exists
  tag="$(printf '%s\n' "$tags" | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -1)" || true
  [ -n "$tag" ] || tag="$(printf '%s\n' "$tags" | grep -E '^v[0-9]' | sort -V | tail -1)" || true
  for a in "$@"; do [ "$prev" != --to ] || want="v${a#v}"; prev="$a"; done   # upgrade --to VERSION: the way back
  if [ -n "$want" ]; then grep -Fxq "$want" <<<"$tags" || die "$repo has no tag $want"; tag="$want"; fi
  [ -n "$tag" ] || die "$repo has no published v* tag"
  TMP="$(mktemp -d "${TMPDIR:-/tmp}/foreman.XXXXXX")" || die "cannot create a temporary directory"
  case " $* " in *" --dry-run "*) printf 'install: dry run — fetching foreman %s into a temporary directory to read its plan; nothing is written to the brain\n' "$tag" >&2 ;; esac
  printf 'install: fetching foreman %s\n' "$tag" >&2
  git -c advice.detachedHead=false clone --quiet --depth 1 --branch "$tag" "$repo" "$TMP/foreman" >&2 || die "cannot clone $repo at $tag"
  local rc=0
  FOREMAN_INSTALLED_FROM="$repo" bash "$TMP/foreman/install.sh" "$@" || rc=$?
  exit "$rc"
}

main() {
  TMP=""
  trap '[ -z "$TMP" ] || rm -rf "$TMP"' EXIT
  local src
  [ -n "$SELF" ] && { [ -f "$(dirname "$SELF")/bin/hw" ] || [ -L "$(dirname "$SELF")/bin/hw" ]; } || piped "$@"
  src="$(cd -P "$(dirname "$SELF")" && pwd)"
  TMP="$(mktemp -d "${TMPDIR:-/tmp}/foreman-setup.XXXXXX")" || die "cannot create a temporary directory"

  local os arch dist tag how="" why="" url gov
  os="$(uname -s | tr 'A-Z' 'a-z')"; arch="$(uname -m)"
  case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
  dist="$src/core/dist/$os-$arch"

  # A tree fetched for a tag carries no binary: take the tag's release asset. A wrong sum stops; no asset goes on to Go.
  tag="${FOREMAN_VERSION:-$(git -C "$src" describe --tags --exact-match 2>/dev/null || true)}"
  if [ ! -f "$dist/hw-core" ] && [ -n "${FOREMAN_INSTALLED_FROM:-}" ] && [[ "$tag" =~ ^v[0-9] ]]; then
    url="${FOREMAN_INSTALLED_FROM%/}/releases/download/$tag"
    if curl -fsSL --max-time 120 "$url/hw-core-$os-$arch.tar.gz" -o "$TMP/a.tgz" && curl -fsSL --max-time 30 "$url/SHA256SUMS" -o "$TMP/sums" \
       && mkdir "$TMP/x" && tar -xzf "$TMP/a.tgz" -C "$TMP/x"; then
      [ "$(grep -F "  $os-$arch/hw-core" "$TMP/sums" | cut -d' ' -f1)" = "$(sha "$TMP/x/hw-core" | cut -d' ' -f1)" ] \
        || die "$url/hw-core-$os-$arch.tar.gz does not match $url/SHA256SUMS — nothing was written"
      mkdir -p "$dist" && cp -p "$TMP"/x/* "$dist/"
    else
      why="could not download hw-core from $url; "
    fi
  fi

  # Beside this file (Homebrew, a packed release, or just downloaded), proved by its own SHA256SUMS; else built here.
  mkdir "$TMP/out"
  if [ -f "$dist/hw-core" ] && [ -f "$dist/SHA256SUMS" ]; then
    ( cd "$dist" && sha -c SHA256SUMS >/dev/null 2>&1 ) || die "$dist/hw-core does not match its SHA256SUMS — nothing was written"
    cp -Rp "$dist" "$TMP/out/"
    how=prebuilt
  else
    gov="$(go version 2>/dev/null | sed -n 's/^go version go\([0-9][0-9]*\.[0-9][0-9]*\).*/\1/p')" || gov=""
    [ -n "$gov" ] && [ "$(printf '1.22\n%s\n' "$gov" | sort -V | head -n 1)" = 1.22 ] \
      || die "${why}hw-core is required and no prebuilt one is here for $os-$arch: install Go 1.22 or newer (https://go.dev/dl) to build it${gov:+ (this one is $gov)} — nothing was written"
    if ! "$src/setup/build-core" --native --out "$TMP/out" >"$TMP/log" 2>&1; then
      tail -n 12 "$TMP/log" | sed 's/^/          /' >&2
      die "hw-core is required and did not build (the builder's output is above): fix it and run this again"
    fi
    [ -f "$TMP/out/$os-$arch/hw-core" ] || die "hw-core is required and your Go builds for another architecture than $os-$arch: use a Go for this machine"
    how="go $gov"
  fi

  local rc=0
  HW_SETUP_SRC="$src" HW_SETUP_STAGED="$TMP/out" HW_SETUP_CORE="$how" "$TMP/out/$os-$arch/hw-core" setup "$@" || rc=$?
  exit "$rc"
}
main "$@"
