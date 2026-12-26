// Every look the layout can show, against every mod. A look is a theme (the app's own
// switch: cmd-shift-P -> theme, which persists); the mods read colors by name only, so
// a look holds for a mod when it defines every name that mod reads. Run: node looks.test.mjs
import assert from "node:assert/strict";
import { existsSync, readdirSync, readFileSync } from "node:fs";

const root = new URL("../../", import.meta.url).pathname;
const NAMES = new Set(["background", "canvas", "chrome", "surface", "popover", "raised", "hover", "selected", "border", "input",
  "foreground", "muted", "dim", "accent", "accent_foreground", "solid", "solid_foreground", "selection", "working", "blocked",
  "done", "idle", "unknown", ...Array.from({ length: 16 }, (_, i) => `ansi${i}`)]);
const HEX = /^#[0-9a-f]{6}([0-9a-f]{2})?$/i;

// What each mod reads: `t.<name>` in its main.js and tokens.js (the theme `t`, not a `.t` property such as the agents tree's `s.t.address`),
// and in fileview.js, where the viewer and Files draw an opened file.
const mods = readdirSync(`${root}mods`).filter((m) => m.startsWith("foreman-"));
const files = (m) => ["main.js", "tokens.js", "fileview.js"].filter((f) => existsSync(`${root}mods/${m}/${f}`));
const reads = new Map(mods.map((m) => [m, new Set(files(m).flatMap((f) =>
  [...readFileSync(`${root}mods/${m}/${f}`, "utf8").matchAll(/(?<![\w.])t\.([a-z_0-9]+)/g)].map((x) => x[1])))]));
for (const [m, names] of reads) for (const n of names) assert.ok(NAMES.has(n), `${m} reads t.${n}, which no theme names`);

// One layout per look (foreman = C, foreman-d, foreman-g): each names its theme file and its fonts, every
// foreman block says its look, and the window is the app's own working mods: drawn stand-ins for them
// (the premium pass's `props.part`) did nothing — no spaces, no tabs (2026-11-09).
const looks = readdirSync(`${root}themes`).filter((f) => f.endsWith(".json")).map((f) => f.slice(0, -5));
const LAYOUTS = { foreman: ["c-mono-signal", "c", "Geist Mono", "Geist Mono"], "foreman-d": ["d-linear", "d", ".SystemUIFont", "JetBrains Mono"],
  "foreman-g": ["g-zed", "g", "IBM Plex Sans", "Lilex"] };
const blocks = (n) => [n, ...(n.children ?? []).flatMap(blocks), ...(n.content?.pane?.header ? [n.content.pane.header] : [])];
for (const [name, [theme, look, ui, mono]] of Object.entries(LAYOUTS)) {
  const lay = JSON.parse(readFileSync(`${root}layouts/${name}.json`, "utf8"));
  // Herdr's terminal_padding is [horizontal, vertical]. Only row rounding may leave space below a full-height TUI.
  assert.equal(lay.terminal_padding?.[1], 0, `${name}: no vertical terminal padding outside the PTY grid`);
  assert.ok(looks.includes(lay.theme), `${name}: theme ${lay.theme} is a file in herdr-app/themes`);
  assert.deepEqual([lay.theme, lay.ui_font, lay.font], [theme, ui, mono], `${name}: theme, UI font and terminal font`);
  for (const b of blocks(lay).filter((b) => b.content?.mod?.startsWith("foreman-") && !["foreman-tabs", "foreman-spaces"].includes(b.content.mod))) {
    // foreman-tabs and foreman-spaces are the shipped tab bar and spaces list cloned: they take their colors from the theme and have no look prop.
    const p = b.content.props ?? {};
    assert.equal(p.look, look, `${name}: block ${b.id ?? "header"} draws look ${look}`);
    assert.equal(p.part, undefined, `${name}: block ${b.id ?? "header"} draws a window part the app's mods own`);
  }
  const mod = (id) => blocks(lay).find((b) => b.id === id)?.content?.mod;
  // The Agents list is foreman's clone of the app's `agents` mod (its rows' icons say brainer or executor); the Spaces list, of `spaces` (its drag).
  assert.deepEqual(["brand", "spaces", "agents", "sidebar-footer", "tabs", "status"].map(mod),
    ["workspace-chrome", "foreman-spaces", "foreman-agents", "workspace-chrome", "foreman-tabs", "workspace-status"], `${name}: the window is the app's own mods, the Spaces list, the Agents list and the tab bar their foreman clones`);
  // The Files panel is foreman's clone of the app's `files` mod (an opened file is drawn as the viewer draws it).
  assert.equal(mod("files"), "foreman-files", `${name}: the Files panel is its foreman clone`);
  const main = blocks(lay).find((b) => b.id === "main")?.content;
  assert.equal(main?.tab, "active", `${name}: the center shows the active tab`);
  assert.ok([undefined, "pane"].includes(main?.pane?.header?.content?.mod), `${name}: a pane header is the app's pane mod`);
}

for (const look of looks) {
  const th = JSON.parse(readFileSync(`${root}themes/${look}.json`, "utf8"));
  const own = { background: th.background, foreground: th.foreground, selection: th.selection, ...th.colors,
    ...Object.fromEntries((th.ansi ?? []).map((c, i) => [`ansi${i}`, c])) };
  assert.equal(th.ansi?.length, 16, `${look}: 16 ansi colors`);
  for (const [k, v] of Object.entries(own)) assert.match(v, HEX, `${look}: ${k} is #rrggbb`);
  // Each mod, under this look: every status/surface color it reads is defined by the theme itself.
  for (const [m, names] of reads) for (const n of names) assert.ok(n in own, `${look} x ${m}: t.${n} is not defined by the theme`);
}

// Look C: cyan is the only chromatic UI color, and it belongs to "waits on you" alone: blocked, and done (an ask or a report).
const c = JSON.parse(readFileSync(`${root}themes/c-mono-signal.json`, "utf8")).colors;
const gray = (h) => h.slice(1, 3) === h.slice(3, 5) && h.slice(3, 5) === h.slice(5, 7);
assert.deepEqual(Object.entries(c).filter(([, v]) => !gray(v)), [["blocked", "#00e5ff"], ["done", "#00e5ff"]]);
// Look D (Linear): indigo accent/done, yellow working, red blocked, on the mockup's canvas/panel/line.
const d = JSON.parse(readFileSync(`${root}themes/d-linear.json`, "utf8")).colors;
assert.deepEqual([d.canvas, d.surface, d.raised, d.border, d.accent, d.working, d.blocked],
  ["#0f1011", "#1a1b1f", "#1f2025", "#26282d", "#5e6ad2", "#f0bf00", "#eb5757"]);


// Look G (Zed One Dark): chrome (title, status bar) lightest, docks (surface), terminal darkest; blue accent/done, git-yellow working, git-red blocked.
const gth = JSON.parse(readFileSync(`${root}themes/g-zed.json`, "utf8"));
const g = gth.colors;
assert.deepEqual([g.chrome, g.surface, gth.background, g.hover, g.selected, g.border, g.accent, g.done, g.working, g.blocked],
  ["#3b414d", "#2f343e", "#282c33", "#363c46", "#454a56", "#464b57", "#74ade8", "#7fb6ec", "#dec184", "#ea858b"]);

// Every look, as the mods draw it: their text colors reach WCAG AA (4.5:1) on the surfaces they sit on —
// the terminal's `background` and the look's dock (tokens.js LOOKS: C chrome, D background, G surface) —
// and the bar text on `chrome` (status bar, title); "waits on you" (`done`: an ask, a report) never
// looks like `working` (the marks are small glyphs: hue must carry it).
const DOCK = { "c-mono-signal": "chrome", "d-linear": "background", "g-zed": "surface" };
const lum = (h) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255)
  .map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4)).reduce((a, v, i) => a + v * [0.2126, 0.7152, 0.0722][i], 0);
const ratio = (a, b) => { const [x, y] = [lum(a), lum(b)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05); };
const far = (a, b) => Math.hypot(...[1, 3, 5].map((i) => parseInt(a.slice(i, i + 2), 16) - parseInt(b.slice(i, i + 2), 16)));
for (const look of looks) {
  const th = JSON.parse(readFileSync(`${root}themes/${look}.json`, "utf8"));
  const t = { ...th.colors, background: th.background, foreground: th.foreground };
  const pairs = [...["background", DOCK[look]].flatMap((bg) => ["foreground", "muted", "dim", "blocked", "done"].map((fg) => [fg, bg])),
    ...["foreground", "muted", "done"].map((fg) => [fg, "chrome"])];
  for (const [fg, bg] of pairs) assert.ok(ratio(t[fg], t[bg]) >= 4.5, `${look}: ${fg} on ${bg} is ${ratio(t[fg], t[bg]).toFixed(2)}:1, under AA`);
  assert.ok(far(t.done, t.working) >= 80, `${look}: done ${t.done} reads like working ${t.working}`);
}

// No mod paints a literal color or names a look: every color is `t.<name>`, so the active theme
// (C, D or G) is what each mod renders with. Same check, per mod, on main.js and tokens.js.
for (const m of mods) for (const f of files(m)) {
  const src = readFileSync(`${root}mods/${m}/${f}`, "utf8");
  // foreman-spaces keeps the app's own avatar palette (`MARK`, "the same in every mod that draws space avatars"): a clone's only change is the drag.
  if (m === "foreman-spaces") continue;
  assert.doesNotMatch(src, /#[0-9a-f]{6}\b|rgba?\(|c-mono|d-linear|g-zed/i, `${m}/${f} hard-codes a color or a look`);
}
console.log(`looks: ${looks.length} look(s) x ${mods.length} mods hold`);

// The recipe is in the brain's own README, which the export replaces with a user page: asked only of the brain tree.
if (existsSync(`${root}../setup/export`)) {
  // A live QA of foreman on the app is isolated all the way down (herdr-app-final-gaps, G1 cause 2): the README says how a probe gets its
  // own brain copy, work root, config dir and MCP config, so that none can write the real brain tree.
  const readme = readFileSync(`${root}README.md`, "utf8");
  const qa = readme.slice(readme.indexOf("### A live QA of foreman on the app is isolated all the way down"));
  assert.ok(qa.length < readme.length, "the README lost its isolated-QA recipe");
  for (const need of ["CLAUDE_CONFIG_DIR=", "stand-in", "bare `hc`", "terminal.keep"]) assert.ok(qa.includes(need), `the isolated-QA recipe no longer says ${need}`);
  // The brain copy and the private config dir are built by herdr-isolated (core/internal/isolated) now (retro-fixes-tools), not spelled out in the README.
  const builder = readFileSync(`${root}../core/internal/isolated/herdr.go`, "utf8");
  for (const need of ["HW_BRAIN_ROOT=", "CLAUDE_CONFIG_DIR="]) assert.ok(builder.includes(need), `herdr-isolated no longer sets ${need}`);
}
