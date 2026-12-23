#!/usr/bin/env bash
# gate-when: ^(install\.sh|scripts/herdr-app\.py|herdr-app/(layouts|themes)/.*|setup/tests/1521-[^/]*\.sh)$ — the installer puts the three Herdr app layouts, themes and mods
#
# README "Three layouts" (B1 of a user test): an install left the Herdr app with no layout. Claims, over a throwaway HOME:
#   1. no app folder: nothing is written for it;
#   2. with one: C, D and G land with this brain's folders in their blocks, their themes and the mods they place;
#   3. a layout of yours with other content survives an install and a second one;
#   4. a second run changes no file; a file this step wrote and you left alone is refreshed.
#
# Run alone:  bash setup/tests/1521-el-instalador-pone-los-tres-layouts-de-la-herdr-app.sh
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"
. "$(dirname "${BASH_SOURCE[0]}")/_install_prereqs.bash"
unset HERDR_APP_HOME HW_BRAIN_ROOT HW_PROJECTS_JSON CLAUDE_CONFIG_DIR
SUBJECT="${SUBJECT_ROOT:-$ROOT}"
export ENGRAM_PORT=9 ENGRAM_DATA_DIR="$TMP/engram" FOREMAN_NO_CORE=1
install_prereq_stubs; export PATH="$STUBS:$PATH"; install_prereq_home
BR="$HOME/brain"; APP="$HOME/.config/herdr-app"
install() { bash "$SUBJECT/install.sh" --brain "$BR" "$@" > "$TMP/out" 2>&1 || { cat "$TMP/out" >&2; fail "install failed"; }; }
snap() { ( cd "$APP" && find . -type f | sort | xargs shasum && find . -type l | sort ); }

install
[ ! -e "$APP" ] || fail "1: an install created $APP on a machine with no Herdr app"

mkdir -p "$APP/layouts"; echo mine > "$APP/layouts/foreman-g.json"
install
for n in foreman foreman-d; do
  [ -f "$APP/layouts/$n.json" ] || fail "2: layout $n.json was not installed"
  grep -q "\"dir\": \"~/work/.cockpit\"" "$APP/layouts/$n.json" || fail "2: $n.json does not name this brain's work folder"
  grep -q "\"projects\": \"~/brain/projects.json\"" "$APP/layouts/$n.json" || fail "2: $n.json does not name this brain's table"
  grep -q "~/agents/" "$APP/layouts/$n.json" && fail "2: $n.json still names the writer's machine"
done
for t in c-mono-signal d-linear g-zed; do [ -f "$APP/themes/$t.json" ] || fail "2: theme $t is missing"; done
for m in $(grep -ho 'foreman-[a-z]*"' "$SUBJECT"/herdr-app/layouts/*.json | grep -v 'foreman-[dg]"' | tr -d '"' | sort -u); do
  [ "$m" = foreman-files ] || [ -d "$SUBJECT/herdr-app/mods/$m" ] || continue
  [ -f "$APP/mods/$m/main.js" ] || fail "2: the mod $m a layout places is not installed"
done
[ -d "$HOME/work/.cockpit" ] || fail "2: the folder the cockpit panel lists was not made"
[ "$(cat "$APP/layouts/foreman-g.json")" = mine ] || fail "3: a layout of yours was overwritten"
grep -q "foreman-g.json is yours" "$TMP/out" || fail "3: the kept layout is not named"

before="$(snap)"; install
[ "$(cat "$APP/layouts/foreman-g.json")" = mine ] || fail "3: a second install overwrote yours"
[ "$(snap)" = "$before" ] || fail "4: a second identical run changed the app's files"

# 4: ours and untouched is refreshed (the record holds what was written, not what the source holds now)
printf 'older\n' > "$APP/themes/d-linear.json"
python3 - "$BR/.herdr-app-installed.json" "$APP/themes/d-linear.json" <<'PY'
import hashlib, json, sys
r = json.load(open(sys.argv[1])); r["themes/d-linear.json"] = hashlib.sha256(open(sys.argv[2], "rb").read()).hexdigest()
json.dump(r, open(sys.argv[1], "w"))
PY
install
cmp -s "$APP/themes/d-linear.json" "$SUBJECT/herdr-app/themes/d-linear.json" || fail "4: a file we wrote and you left alone was not refreshed"
pass "the installer puts the three layouts, their themes and mods, and keeps yours"

# 5: a fresh app shows "main" (it writes that by itself) or no key; the first install of the layouts selects C. A stand-in
# herdr-app answers for the window: status 2 as measured with the app closed, 0 with it open.
mkdir -p "$TMP/cli"; printf '#!/bin/sh\necho "$HERDR_APP_HOME $*" >> "%s"\nexit "${STUB_APP_RC:-2}"\n' "$TMP/cli.log" > "$TMP/cli/herdr-app"; chmod +x "$TMP/cli/herdr-app"
PATH="$TMP/cli:$PATH"
shown() { python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("layout", "none"))' "$APP/shared.json"; }
fresh() { rm -f "$BR/.herdr-app-installed.json" "$APP/layouts/foreman.json" "$TMP/cli.log"; printf '%s' "$1" > "$APP/shared.json"; }
for state in '{"frame.welcomed":"skipped"}' '{"frame.welcomed":"skipped","layout":"main"}'; do
  fresh "$state"; install
  [ "$(shown)" = foreman ] || fail "5: an install over a fresh closed app ($state) did not select the foreman layout: $(cat "$APP/shared.json")"
  grep -q '"frame.welcomed"' "$APP/shared.json" || fail "5: selecting the layout dropped the app's other keys"
done
before="$(snap)"; install
[ "$(snap)" = "$before" ] || fail "5: a second install changed the app's files"
printf '{"layout":"main"}' > "$APP/shared.json"; install
[ "$(shown)" = main ] || fail "5: a second install took back the main layout you returned to"
fresh '{"layout":"mine"}'; install
[ "$(shown)" = mine ] && [ ! -e "$TMP/cli.log" ] || fail "5: a layout of your own was not kept"
fresh '{"layout":"main"}'; echo '{"mine":1}' > "$APP/layouts/foreman.json"; install
[ "$(shown)" = main ] || fail "5: your own foreman.json was kept and the app was switched to it"
fresh '{"layout":"main"}'; chmod 400 "$APP/shared.json"; install; chmod 600 "$APP/shared.json"
[ -s "$BR/.herdr-app-installed.json" ] || fail "5: an app file nobody can write lost the install record"
fresh '{}'; STUB_APP_RC=0 install
grep -qx "$APP do layout.switch --name foreman" "$TMP/cli.log" || fail "5: an open app was not told to show the foreman layout"
[ "$(cat "$APP/shared.json")" = '{}' ] || fail "5: the installer wrote the file an open app owns"
pass "a fresh app opens on the foreman layout, open or closed; a chosen layout is kept"
