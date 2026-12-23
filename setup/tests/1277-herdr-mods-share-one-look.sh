#!/usr/bin/env bash
# The foreman mods of the Herdr app (herdr-app/mods/foreman-*) read as one
# product only while they draw from one token set: colors by theme name, one type
# scale, one spacing scale, one radius. The app refuses a module import from
# outside a mod's own folder (measured with `herdr-app check`, 2026-11-09), so the
# set is a file, tokens.js, copied into each mod. This subject fails while the
# copies differ, or while a mod stops importing its copy. The same holds for the
# markdown renderer (md.js, mdview.js) and for the one way a file is drawn
# (filekind.js, fileview.js), which the viewer pane and the Files panel share.
#
# Run alone while working on this subject:
#     bash setup/tests/1277-herdr-mods-share-one-look.sh
. "$(dirname "${BASH_SOURCE[0]}")/_common.sh"

MODS="$ROOT/herdr-app/mods"
REF="$MODS/foreman-cockpit/tokens.js"
[ -f "$REF" ] || fail "the token set is missing: $REF"

for mod in foreman-cockpit foreman-issues foreman-viewer foreman-ports foreman-history; do
  copy="$MODS/$mod/tokens.js"
  [ -f "$copy" ] || fail "$mod has no tokens.js: copy $REF into it"
  cmp -s "$REF" "$copy" || fail "$mod/tokens.js differs from foreman-cockpit/tokens.js: edit one, copy it to the others"
  grep -q 'from "./tokens.js"' "$MODS/$mod/main.js" || fail "$mod/main.js does not import ./tokens.js"
done
pass "the five foreman mods import one identical tokens.js"

# foreman-files is the app's Files panel, cloned: its tree keeps the app's own look, and only the file it
# opens is drawn in foreman's, through fileview.js. So its copy is held the same, and that module imports it.
cmp -s "$REF" "$MODS/foreman-files/tokens.js" || fail "foreman-files/tokens.js differs from foreman-cockpit/tokens.js: edit one, copy it to the others"
grep -q 'from "./tokens.js"' "$MODS/foreman-files/fileview.js" || fail "foreman-files/fileview.js does not import ./tokens.js"
pass "foreman-files draws an opened file from the same tokens.js"

# The markdown renderer (md.js parses, mdview.js draws) is drawn by three mods: issues, viewer, files.
for f in md.js mdview.js; do
  for mod in foreman-viewer foreman-files; do
    cmp -s "$MODS/foreman-issues/$f" "$MODS/$mod/$f" || fail "$mod/$f differs from foreman-issues/$f: edit one, copy it to the others"
  done
done
for mod in foreman-issues; do
  grep -q 'from "./mdview.js"' "$MODS/$mod/main.js" || fail "$mod/main.js does not draw markdown through ./mdview.js"
done
pass "issues, viewer and files carry one identical md.js and mdview.js"

# One file is drawn one way (filekind.js says what it is, fileview.js draws it) by two mods: the viewer pane and
# the Files panel. Each main.js opens and draws a file through that module only: a main.js that makes its own
# editor or its own markdown is a second renderer, which is what Files was (raw markdown) before it was cloned.
for f in filekind.js fileview.js; do
  cmp -s "$MODS/foreman-viewer/$f" "$MODS/foreman-files/$f" || fail "foreman-files/$f differs from foreman-viewer/$f: edit one, copy it to the other"
done
for mod in foreman-viewer foreman-files; do
  grep -q 'from "./mdview.js"' "$MODS/$mod/fileview.js" || fail "$mod/fileview.js does not draw markdown through ./mdview.js"
  grep -q 'from "./fileview.js"' "$MODS/$mod/main.js" || fail "$mod/main.js does not draw a file through ./fileview.js"
  grep -Eq 'openFile\(' "$MODS/$mod/main.js" && grep -Eq 'drawFile\(' "$MODS/$mod/main.js" || fail "$mod/main.js does not open and draw its file with fileview.js's openFile and drawFile"
  ! grep -Eq 'EditorState|Editor\.new|TextView|parseBlocks' "$MODS/$mod/main.js" || fail "$mod/main.js draws a file on its own (an editor or markdown outside fileview.js): a second renderer"
done
pass "the viewer and Files draw a file through one identical filekind.js and fileview.js, and nowhere else"

# What a send that could not return an exit code means (thrown.js) is said once: the Issues handoff defines it, and
# the Cockpit's buttons report a cut-off reply with the same words. The app refuses an import from another mod's
# folder, so the Cockpit holds a byte-identical copy and actions.js imports it.
cmp -s "$MODS/foreman-issues/thrown.js" "$MODS/foreman-cockpit/thrown.js" || fail "foreman-cockpit/thrown.js differs from foreman-issues/thrown.js: edit one, copy it to the other"
grep -q 'from "./thrown.js"' "$MODS/foreman-issues/handoff.js" || fail "foreman-issues/handoff.js does not take thrown from ./thrown.js"
grep -q 'from "./thrown.js"' "$MODS/foreman-cockpit/actions.js" || fail "foreman-cockpit/actions.js does not take thrown from ./thrown.js"
pass "the Cockpit's buttons and the Issues handoff say a cut-off send in one identical thrown.js"
