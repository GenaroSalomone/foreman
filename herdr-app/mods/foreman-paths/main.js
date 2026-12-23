// The file paths on the focused terminal's screen, newest first; choosing one opens it in the Files panel.
// The app's counterpart of the herdr TUI's ide-view picker (prefix+f). Opened by a key (keys.json:
// "<key>": "mod.open:foreman-paths") or `herdr-app do mod.open --name foreman-paths`. ↑/↓ and Enter, a click,
// Esc to leave; the same as commands while it is open: foreman-paths.next, .prev, .open, .close.
// The app has no hook for a click on a terminal link, so this is how a printed path is opened.
// It does not draw the file: it asks foreman-files to (shared "foreman.files.open") and shows that panel.
import { View, div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { closeOverlay, exec, focused, hc, home, layout, nextCommand, panes, props, run, setShared, spaces, theme } from "herdr";
import { asked, candidates, reveal, rows } from "./paths.js";

const FILES = "foreman-files", OPEN = "foreman.files.open", HISTORY = 200;

// The terminal the keyboard was on when the picker opened, its folder and its machine (as Files reads them).
function origin() {
  const f = focused(), space = spaces().find((s) => s.active);
  const pane = f?.pane ? panes().find((p) => p.pane === f.pane) : null;
  const on = f?.pane === null ? (f.terminal?.includes("/") ? f.terminal.split("/")[0] : null) : space?.machine ?? null;
  return { terminal: f?.terminal ?? null, cwd: pane?.cwd || f?.cwd || space?.folder || null, on };
}

export default class Paths extends View {
  init(_props, cx) {
    this.rows = []; this.at = 0;
    this.handle = cx.focus_handle();
    this.handle.focus();
    cx.timer.after(300, () => this.handle.focus());
    const from = origin();
    this.note = from.terminal ? "Reading the screen…" : "No terminal has the focus: there is no screen to read paths from";
    if (from.terminal) cx.spawn(async (cx) => {
      try { this.rows = await this.read(from); this.note = this.rows.length ? null : "No file paths on this terminal's screen"; }
      catch (e) { this.note = `Cannot read the paths on screen: ${String(e?.message ?? e)}`; }
      cx.notify();
    });
    cx.spawn(async (cx) => { for (;;) { this.command(await nextCommand(), cx); cx.notify(); } });
  }

  // The screen and the HISTORY lines above it, what in it names a file, and which of those are on disk.
  async read({ terminal, cwd, on }) {
    const screen = await hc(["read", terminal, "--lines", String(HISTORY)]);
    if (screen.code !== 0) throw new Error(screen.stderr || `hc read ${terminal} failed`);
    const top = cwd ? await exec("git", ["rev-parse", "--show-toplevel"], { cwd, on }).catch(() => null) : null;
    const bases = [cwd, top?.code === 0 ? top.stdout.trim() : null].filter(Boolean), mine = on ? "" : home();
    const groups = candidates(screen.stdout, { bases, home: mine }), ask = asked(groups);
    const found = ask.length ? await exec("sh", ["-c", 'for p; do [ -f "$p" ] && printf "%s\\0" "$p"; done; :', "paths", ...ask], { on }) : { code: 0, stdout: "" };
    if (found.code !== 0) throw new Error(found.stderr || "cannot check which paths exist");
    return rows(groups, new Set(found.stdout.split("\0").filter(Boolean)), { cwd: cwd ?? "", home: mine });
  }

  command(name, cx) {
    const n = this.rows.length;
    if (name === "close") this.close();
    else if (name === "next" && n) this.at = (this.at + 1) % n;
    else if (name === "prev" && n) this.at = (this.at + n - 1) % n;
    else if (name === "open" && n) this.choose(this.rows[this.at]);
  }

  close() { closeOverlay(props().overlay); }

  // Files takes the request when it starts (a hidden block is not loaded: the panel is shown first) or, already
  // in sight, on its `open` command.
  choose(row) {
    setShared(OPEN, { path: row.path, at: Date.now() });
    for (const step of reveal(layout(), FILES)) run(step.command, step.args);
    run(`${FILES}.open`);
    this.close();
  }

  render() {
    const t = theme();
    return v_flex().id("foreman-paths").track_focus(this.handle).w_full().min_h(0).p(18).gap(10).bg(t.popover).text_size(13).text_color(t.foreground)
      .on_key_down((e, cx) => {
        const name = { down: "next", up: "prev", enter: "open", escape: "close" }[e.key];
        if (!name) return;
        this.command(name, cx); cx.stop_propagation(); cx.notify();
      })
      .child(h_flex().items_center()
        .child(div().flex_1().text_size(15).font_semibold().child("Paths on screen"))
        .child(div().id("foreman-paths-esc").px(6).py(2).rounded(5).text_size(11).text_color(t.dim).cursor_pointer().hover((s) => s.bg(t.hover)).on_click(() => this.close()).child("esc")))
      .child(v_flex().id("foreman-paths-rows").flex_1().min_h(0).overflow_y_scrollbar()
        .children(this.rows.map((row, i) => h_flex().id(`foreman-path-${i}`).h(28).flex_none().px(8).gap(8).items_center().rounded(7).cursor_pointer().hover((s) => s.bg(t.hover))
          .when(i === this.at, (el) => el.bg(t.hover))
          .on_click(() => this.choose(row))
          .child(div().flex_1().min_w(0).truncate().text_color(row.missing ? t.dim : t.foreground).child(row.label))
          .when(row.missing, (el) => el.child(div().flex_none().text_size(11).text_color(t.ansi1).child("missing")))))
        .when(Boolean(this.note), (el) => el.child(div().p(8).text_size(12).text_color(t.dim).child(this.note))));
  }
}
