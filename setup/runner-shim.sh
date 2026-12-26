# runner-shim.sh — sourced by the shims of foreman-dev (setup/test-hw and its like): build foreman-dev from their own tree, never the release
# binaries of core/dist, and become it under the script's name (`ps` readers look for setup/test-hw). go build does nothing when up to date.
runner_build() { # <root>: its core/dist/dev/foreman-dev, built
  local root="$1" cache="${GOCACHE:-}"
  [ -n "$cache" ] || [ ! -f "$root/setup/gocache.sh" ] || cache="$(. "$root/setup/gocache.sh" && gocache_default)"
  (cd "$root/core" && env -u GOFLAGS ${cache:+GOCACHE="$cache"} CGO_ENABLED=0 GOTOOLCHAIN=local GOWORK=off go build -trimpath -buildvcs=false -o "$root/core/dist/dev/foreman-dev" ./cmd/foreman-dev)
}

runner_exec() { # <script> <foreman-dev arguments>...
  local as="$1" root bin; shift
  root="$(cd -P "$(dirname "$as")/.." && pwd)"
  while [ "$root" != / ] && [ ! -f "$root/core/go.mod" ]; do root="$(dirname "$root")"; done  # setup/x and setup/release/x alike
  bin="$root/core/dist/dev/foreman-dev"
  if ! runner_build "$root"; then
    printf 'not ok - %s: foreman-dev did not build from %s/core, so nothing ran\n' "${as##*/}" "$root" >&2
    exit 1
  fi
  exec -a "$as" "$bin" "$@"
}
