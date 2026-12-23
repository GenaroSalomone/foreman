// One file, drawn by its kind (filekind.js): markdown rendered, an image drawn, everything else as
// read-only text in the editor, with the theme's syntax colors. The viewer pane and the Files panel
// both draw a file through this module, so a file looks the same in either. The same file sits in
// both mods, because the app refuses an import from outside a mod's folder: edit one, copy it to
// the other — setup/tests/1277 fails while the copies differ.
import { div, image } from "gpui-kit";
import { v_flex, Editor, EditorState } from "gpui-base";
import { appHome, settings, theme } from "herdr";
import { clip, fileKind, imageSrc, language } from "./filekind.js";
import { markdown } from "./mdview.js";
import { SPACE, TEXT } from "./tokens.js";

/**
 * What a pane keeps for the file it shows. `text` is what readTextFile gave (null: gone, or too
 * large); an image needs none. Making the editor needs a live host call, so call this from `init`
 * or a handler, never from `render`, and hand the result to `closeFile` when the file leaves.
 * `wrap`: long lines wrap instead of running off the pane's edge. `src`: where the app can draw an
 * image from, when the pane found that out itself (a copy inside the app's folder); without it an image
 * is drawn only from inside that folder. `images: false`: an image that cannot be drawn is shown as
 * the text it holds, like any other file.
 */
export function openFile(path, text, { wrap = false, images = true, src = null } = {}) {
  const kind = fileKind(path, text, { images }), view = { path, kind };
  if (kind === "markdown") view.text = clip(text);
  if (kind === "image") view.src = src ?? imageSrc(path, appHome());
  if (kind === "code") {
    const t = theme();
    view.code = EditorState.new({ language: language(path), value: clip(text), readonly: true, soft_wrap: wrap,
      font_family: settings().font_family, font_size: TEXT.body,
      syntax: { keyword: t.ansi5, string: t.ansi2, comment: t.dim, function: t.ansi4, type: t.ansi3, number: t.ansi1, constant: t.ansi6 } });
  }
  return view;
}

/** Releases the editor a file was given. Safe on null and on a file already closed. */
export function closeFile(view) {
  view?.code?.release();
  if (view) view.code = null;
}

/** A pane's one-line answer where there is nothing to draw. */
export const note = (text, t) => div().p(SPACE.md).text_color(t.dim).child(text);

/** The body of a pane showing `view`; `key` prefixes its element ids, so two panes never collide. */
export function drawFile(view, t, key) {
  if (view.kind === "missing") return note("This file is no longer available, or larger than the 1 MiB the app reads", t);
  if (view.kind === "binary") return note("Binary file · no preview", t);
  if (view.kind === "image") {
    return view.src
      ? v_flex().flex_1().min_h(0).p(SPACE.sm).items_center().justify_center().child(image(view.src).max_w_full().max_h_full())
      : note(`The app draws images only from inside ${appHome().replace(/\/+$/, "")}/; this one is elsewhere.`, t);
  }
  if (view.kind === "markdown") {
    return v_flex().id(key).flex_1().min_h(0).p(SPACE.md).text_size(TEXT.body).overflow_y_scrollbar().child(markdown(view.text, key, t));
  }
  return view.code ? Editor.new(view.code).flex_1().min_h(0) : note("Cannot show this file", t);
}
