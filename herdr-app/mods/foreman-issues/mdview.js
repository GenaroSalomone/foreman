// Markdown, drawn the foreman way: block by block (md.js), in the active theme's tokens.
// Inline marks (bold, links, `code`) stay with TextView.markdown. The same file sits in
// every mod that draws markdown (issues, viewer, files), because the app refuses an
// import from outside a mod's folder: edit one, copy it to the others — setup/tests/1277
// fails while the copies differ.
import { div } from "gpui-kit";
import { h_flex, v_flex, TextView } from "gpui-base";
import { parseBlocks } from "./md.js";
import { RADIUS, SPACE, TEXT } from "./tokens.js";

function block(b, key, t) {
  const inline = (text, color, id = key) => TextView.markdown(id, text).flex_none().w_full().min_w(0).text_color(color ?? t.foreground);
  if (b.t === "h") return div().pt(SPACE.sm).font_semibold().text_size(b.level <= 2 ? 15 : TEXT.body + 1).child(b.text);
  if (b.t === "hr") return div().h(1).w_full().bg(t.border);
  if (b.t === "code") {
    // A fence longer than any backtick run inside, or a body holding ``` would close it early.
    const fence = "`".repeat(Math.max(3, ...(b.text.match(/`+/g) ?? []).map((r) => r.length + 1)));
    return div().w_full().min_w(0).p(SPACE.sm).rounded(RADIUS).bg(t.selected).text_size(TEXT.label)
      .child(TextView.markdown(key, fence + b.lang + "\n" + b.text + "\n" + fence).flex_none().w_full());
  }
  if (b.t === "table") {
    // Equal flex columns, so every row lines up; a cell wraps inside its column and is never cut.
    const row = (cells, r, head) => h_flex().w_full().min_w(0).items_start().gap(SPACE.sm).py(2)
      .when(!head, (d) => d.border_t(1).border_color(t.border))
      .children(cells.map((c, n) => div().flex_1().min_w(0).when(head, (d) => d.font_semibold()).child(inline(c, undefined, `${key}-${r}-${n}`))));
    return v_flex().w_full().min_w(0).text_size(TEXT.label).child(row(b.head, 0, true)).children(b.rows.map((c, r) => row(c, r + 1, false)));
  }
  if (b.t === "quote") return v_flex().w_full().min_w(0).pl(SPACE.sm).border_l(2).border_color(t.border).child(inline(b.text, t.muted));
  if (b.t === "list") {
    return v_flex().w_full().min_w(0).gap(2).children(b.items.map((it, n) => h_flex().w_full().min_w(0).gap(SPACE.sm).items_start()
      .child(div().flex_none().w(16).text_color(t.dim).child(b.ordered ? `${n + 1}.` : "•"))
      .child(div().flex_1().min_w(0).child(inline(it, undefined, `${key}-${n}`)))));
  }
  return inline(b.text);
}

/** `text` as styled blocks; `key` prefixes every TextView id, so two on one screen never collide. */
export const markdown = (text, key, t) =>
  v_flex().w_full().min_w(0).gap(SPACE.sm).children(parseBlocks(text).map((b, i) => block(b, `${key}-${i}`, t)));
