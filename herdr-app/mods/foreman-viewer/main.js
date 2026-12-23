// One file in a pane: markdown rendered, images drawn, everything else as read-only text.
// What a file is and how it is drawn live in filekind.js and fileview.js, which Files shares.
import { View, div } from "gpui-kit";
import { v_flex } from "gpui-base";
import { props, readTextFile, theme } from "herdr";
import { isImage } from "./filekind.js";
import { closeFile, drawFile, note, openFile } from "./fileview.js";
import { bar, TEXT } from "./tokens.js";

export default class ForemanViewer extends View {
  init(_props, cx) {
    this.file = props()?.file ?? null;
    this.view = null;
    this.error = null;
    if (!this.file) return;
    if (isImage(this.file)) { this.view = openFile(this.file); return; }
    const file = this.file;
    cx.spawn(async (cx) => {
      try { this.view = openFile(file, await readTextFile(file)); }
      catch { this.error = "Cannot read this file"; }
      finally { cx.notify(); }
    });
  }

  async close() { closeFile(this.view); }

  render() {
    const t = theme();
    return v_flex().id("foreman-viewer").size_full().min_h(0).bg(t.background).text_color(t.foreground).text_size(TEXT.body)
      .child(bar(t)
        .child(div().flex_1().min_w(0).truncate().text_color(t.muted).child(this.file ?? "No file")))
      .child(this.body(t));
  }

  body(t) {
    if (!this.file) return note("Open a file: pane.split:right { mod: \"foreman-viewer\", props: { file } }", t);
    if (this.error) return note(this.error, t);
    if (!this.view) return note("Loading…", t);
    return drawFile(this.view, t, "foreman-viewer-md");
  }
}
