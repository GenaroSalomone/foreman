// A file is drawn by its kind: markdown rendered, code and plain text in the read-only editor, an image
// drawn, a binary or missing file as one line. Run: node fileview.test.mjs (setup/tests/1272 runs it).
// filekind.js decides the kind and runs as it is; fileview.js draws it, and main.js (the Files panel) opens
// it, with the app's modules, which do not exist under node: each call is recorded here instead of drawn.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, utimesSync, writeFileSync } from "node:fs";
import { register } from "node:module";
import { tmpdir } from "node:os";
import { MAX, clip, ext, fileKind, imageSrc, isImage, language } from "./filekind.js";
import { CACHE_DIR, KEEP_DAYS, SCRIPT, pictureSrc } from "./picture.js";

// The kind, from the name and from what readTextFile gave.
assert.equal(fileKind("/r/CLAUDE.md", "# Rules"), "markdown");
assert.equal(fileKind("/r/NOTES.MARKDOWN", "x"), "markdown", "the extension is read in any case");
assert.equal(fileKind("/r/core/reap.go", "package main"), "code");
assert.equal(fileKind("/r/notes.txt", "plain"), "code", "plain text is the editor with no language");
assert.equal(fileKind("/r/Makefile", "all:"), "code", "no extension is still text");
assert.equal(fileKind("/r/logo.png", undefined), "image", "an image is told by its name and never read");
assert.equal(fileKind("/r/logo.png", "\x89PNG\0"), "image");
assert.equal(fileKind("/r/a.out", "\x7fELF\0\0"), "binary");
assert.equal(fileKind("/r/doc.md", "# t\0"), "binary", "a NUL byte wins over the name");
assert.equal(fileKind("/r/gone.go", null), "missing");
assert.equal(fileKind("/r/gone.md", null), "missing");
// An image that cannot be drawn where it is is judged by its text, like any other file.
assert.equal(fileKind("/r/icon.svg", "<svg/>", { images: false }), "code");
assert.equal(fileKind("/r/logo.png", "\x89PNG\0", { images: false }), "binary");
assert.equal(fileKind("/r/logo.png", null, { images: false }), "missing");
for (const e of ["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "svg"]) assert.ok(isImage(`/r/x.${e}`), `${e} is an image`);
assert.ok(!isImage("/r/png"), "a file named png has no extension");
assert.ok(!isImage("/r/x.md"));

// The editor's language: the extension, or the editor's own name for it; both tables this module replaced.
assert.equal(ext("/r/a.b/c.Go"), "go");
assert.equal(ext("/r/Makefile"), "makefile");
assert.deepEqual(["x.go", "x.ts", "x.tsx", "x.mjs", "x.cts", "x.sh", "x.zsh", "x.yml", "x.toml", "x.jsonc", "x.svelte", "x.vue", "Makefile"].map(language),
  ["go", "js", "js", "js", "js", "bash", "bash", "yaml", "yaml", "json", "html", "html", "makefile"]);

// The limits: 400 KB of text, then a note; an image only from inside the app's own folder.
assert.equal(clip("a".repeat(MAX)), "a".repeat(MAX));
assert.equal(clip("a".repeat(MAX + 5)), "a".repeat(MAX) + "\n… (truncated)");
assert.equal(imageSrc("/home/u/.config/herdr-app/mods/x/logo.png", "/home/u/.config/herdr-app/"), "mods/x/logo.png");
assert.equal(imageSrc("/home/u/.config/herdr-app/mods/x/logo.png", "/home/u/.config/herdr-app"), "mods/x/logo.png", "with or without the trailing slash");
assert.equal(imageSrc("/home/u/repo/logo.png", "/home/u/.config/herdr-app/"), null);
assert.equal(imageSrc("/home/u/.config/herdr-app-2/logo.png", "/home/u/.config/herdr-app"), null, "a sibling folder is not inside");

// An image elsewhere on this machine is copied into the app's cache, named by its content, and drawn from there
// (picture.js; the copy is a real `sh` run here, as it is in the app).
{
  const sh = (cmd, args) => new Promise((done) => execFile(cmd, args, (e, stdout, stderr) => done({ code: e ? e.code ?? 1 : 0, stdout, stderr })));
  const dir = mkdtempSync(`${tmpdir()}/foreman-files-`), home = `${dir}/app home`, repo = `${dir}/re po`;
  mkdirSync(home); mkdirSync(repo);
  const io = { exec: sh, appHome: () => `${home}/` }, cache = `${home}/${CACHE_DIR}`;
  writeFileSync(`${repo}/shot.PNG`, "\x89PNG one");
  const src = await pictureSrc(io, `${repo}/shot.PNG`, null);
  assert.match(src, /^cache\/foreman-files\/\d+-\d+\.png$/, "the copy is named by its content, inside the app's folder");
  assert.equal(readFileSync(`${home}/${src}`, "utf8"), "\x89PNG one", "and holds the image");
  assert.equal(await pictureSrc(io, `${repo}/shot.PNG`, null), src, "an unchanged image is the same copy");
  assert.equal(readdirSync(cache).length, 1, "never copied twice");
  writeFileSync(`${repo}/shot.PNG`, "\x89PNG two!");
  const edited = await pictureSrc(io, `${repo}/shot.PNG`, null);
  assert.notEqual(edited, src, "an edited image is a new picture");
  assert.equal(readFileSync(`${home}/${edited}`, "utf8"), "\x89PNG two!");
  // A copy nobody opened for KEEP_DAYS goes when another image is copied; one opened since stays.
  const old = new Date(Date.now() - (KEEP_DAYS + 2) * 86400e3);
  utimesSync(`${home}/${src}`, old, old); utimesSync(`${home}/${edited}`, old, old);
  writeFileSync(`${cache}/keep.txt`, "not a copy"); utimesSync(`${cache}/keep.txt`, old, old);
  assert.equal(await pictureSrc(io, `${repo}/shot.PNG`, null), edited, "opened again");
  writeFileSync(`${repo}/icon.svg`, "<svg/>");
  const svg = await pictureSrc(io, `${repo}/icon.svg`, null);
  assert.match(svg, /\.svg$/);
  assert.deepEqual([existsSync(`${home}/${src}`), existsSync(`${home}/${edited}`), existsSync(`${cache}/keep.txt`)], [false, true, true],
    "the stale copy is pruned; the one opened again and a file that is not a copy stay");
  // What cannot be drawn: null, and nothing is copied.
  const before = readdirSync(cache).length;
  assert.equal(await pictureSrc(io, `${repo}/shot.PNG`, "box"), null, "an image on another machine");
  assert.equal(await pictureSrc(io, `${repo}/notes.md`, null), null, "not an image");
  assert.equal(await pictureSrc(io, `${repo}/gone.png`, null), null, "an image that is gone");
  writeFileSync(`${repo}/big.png`, "x".repeat(64));
  const tiny = { ...io, exec: (cmd, args) => sh(cmd, args.map((a, i) => (i === 6 ? "32" : a))) }; // MAX_BYTES, lowered
  assert.equal(await pictureSrc(tiny, `${repo}/big.png`, null), null, "an image over the size limit");
  assert.equal(await pictureSrc({ ...io, exec: async () => { throw new Error("cannot start sh"); } }, `${repo}/shot.PNG`, null), null, "no sh on this machine");
  assert.equal(readdirSync(cache).length, before);
  // An image already inside the app's folder is drawn where it is.
  assert.equal(await pictureSrc({ ...io, exec: async () => assert.fail("copied") }, `${home}/mods/x/logo.png`, null), "mods/x/logo.png");
  assert.ok(SCRIPT.includes('"$1"') && !SCRIPT.includes("${"), "paths are positional arguments");
}

// The app's modules, recorded: an element is its name, its arguments, the calls chained on it and its children.
const made = { states: [], released: 0 };
const el = (name, args) => {
  const node = { name, args, calls: [], kids: [] };
  // `then` stays undefined: an element handed back by an async function is a value, not a promise.
  const self = new Proxy(node, { get: (o, k) => (k in o || k === "then" ? o[k] : (...a) => {
    o.calls.push([k, a]);
    if (k === "child") o.kids.push(a[0]);
    if (k === "children") o.kids.push(...a[0]);
    return k === "when" && a[0] ? a[1](self) : self;
  }) });
  return self;
};
// The machine the panel sees: one space in /r, the files readTextFile answers, and what a layout block passed.
const app = globalThis.__app = { el, home: "/home/u/.config/herdr-app", props: {}, files: {}, reads: [], copies: [], copy: true,
  // git: not a repo; the picture script: the copy's name, or its refusal; anything else is the folder listing.
  exec: async (cmd, args) => {
    if (cmd === "git") return { code: 1, stdout: "", stderr: "" };
    if (args?.[1] === '[ -f "$1" ]') return { code: args[3] in app.files ? 0 : 1, stdout: "", stderr: "" };
    if (args?.[1] !== SCRIPT) return { code: 0, stdout: "f\0CLAUDE.md\0", stderr: "" };
    app.copies.push(args[3]);
    return app.copy ? { code: 0, stdout: `1234-56.${args[5]}`, stderr: "" } : { code: 5, stdout: "", stderr: "larger than 20971520 bytes" };
  },
  spaces: [{ active: true, id: "s1", folder: "/r", machine: null }],
  state: (options) => { const s = { options, release: () => { made.released++; return true; } }; made.states.push(s); return s; },
  read: async (path, options) => { app.reads.push([path, options?.on ?? null]); return path in app.files ? app.files[path] : null; } };
const stub = (src) => "data:text/javascript," + encodeURIComponent("const g = globalThis.__app;" + src);
const APP = {
  "gpui-kit": stub("export class View {} export const div = (...a) => g.el('div', a); export const image = (...a) => g.el('image', a);"
    + "export const svg = (...a) => g.el('svg', a);"),
  "gpui-base": stub("export const v_flex = (...a) => g.el('v_flex', a); export const h_flex = (...a) => g.el('h_flex', a);"
    + "export const Editor = { new: (s) => g.el('Editor', [s]) }; export const EditorState = { new: (o) => g.state(o) };"
    + "export const TextView = { markdown: (...a) => g.el('TextView.markdown', a) };"),
  herdr: stub("export const appHome = () => g.home; export const settings = () => ({ font_family: 'Mono' });"
    + "export const theme = () => g.theme; export const props = () => g.props; export const shared = (k) => g.shared?.[k] ?? null;"
    + "export const nextCommand = () => new Promise((got) => { g.command = got; });"
    + "export const spaces = () => g.spaces; export const panes = () => []; export const focused = () => null;"
    + "export const window = () => ({ platform: 'macos' }); export const readTextFile = (...a) => g.read(...a);"
    + "export const exec = (...a) => g.exec(...a);"
    + "export const watchFolder = () => new Promise(() => {});"),
};
register("data:text/javascript," + encodeURIComponent(`const APP = ${JSON.stringify(APP)};
export async function resolve(spec, context, next) { return spec in APP ? { url: APP[spec], shortCircuit: true } : next(spec, context); }`));
const { closeFile, drawFile, openFile } = await import("./fileview.js");

const t = new Proxy({}, { get: (_o, k) => `theme.${String(k)}` });
globalThis.__app.theme = t;
const tree = (n) => (n && n.name ? [n, ...n.kids.flatMap(tree)] : []);
const names = (n) => tree(n).map((x) => x.name);
const said = (n) => tree(n).flatMap((x) => x.kids.filter((k) => typeof k === "string")).join(" ");
const drawn = (path, text, options) => {
  const before = made.states.length, view = openFile(path, text, options);
  return { view, root: drawFile(view, t, "k"), states: made.states.slice(before) };
};

// Markdown is rendered: every block goes through TextView.markdown, and no editor is made for it.
{
  const md = "# Title\n\n**bold** text\n\n| a | b |\n| --- | --- |\n| 1 | 2 |\n\n```go\npackage main\n```\n";
  const { view, root, states } = drawn("/r/CLAUDE.md", md, { wrap: true });
  assert.equal(view.kind, "markdown");
  assert.equal(states.length, 0, "markdown makes no editor");
  assert.ok(!names(root).includes("Editor"), "markdown is not shown as raw text in the editor");
  const blocks = tree(root).filter((x) => x.name === "TextView.markdown").map((x) => x.args[1]);
  for (const cell of ["a", "b", "1", "2"]) assert.ok(blocks.includes(cell), `table cell ${cell} reaches the markdown renderer as its own column`);
  assert.ok(!blocks.some((b) => b.includes("|")), "no pipe-table row is drawn as raw text");
  assert.ok(blocks.some((b) => b.includes("**bold**")), "inline marks reach the markdown renderer");
  assert.ok(blocks.some((b) => b.startsWith("```go\npackage main")), "a fenced block is drawn as code");
  assert.ok(said(root).includes("Title"), "a heading is drawn as a heading, not as `# Title`");
  assert.ok(!said(root).includes("# Title"));
  assert.ok(root.calls.some(([k]) => k === "overflow_y_scrollbar"), "a long document scrolls");
}

// Code: the read-only editor in the file's language, with the theme's syntax colors; long lines wrap when asked.
{
  const { view, root, states } = drawn("/r/core/reap.go", "package main\n", { wrap: true });
  assert.equal(view.kind, "code");
  assert.equal(states.length, 1);
  const o = states[0].options;
  assert.deepEqual([o.language, o.value, o.readonly, o.soft_wrap, o.font_family], ["go", "package main\n", true, true, "Mono"]);
  assert.deepEqual(o.syntax, { keyword: "theme.ansi5", string: "theme.ansi2", comment: "theme.dim", function: "theme.ansi4",
    type: "theme.ansi3", number: "theme.ansi1", constant: "theme.ansi6" });
  assert.equal(root.name, "Editor");
  assert.equal(root.args[0], states[0], "the editor draws the state made for this file");
  assert.ok(!names(root).includes("TextView.markdown"));
  closeFile(view);
  assert.equal(made.released, 1, "closing the file releases its editor");
  closeFile(view);
  assert.equal(made.released, 1, "and only once");
  closeFile(null);
}
// Plain text wraps the same way; without `wrap` (the viewer pane) the editor keeps its own default.
assert.equal(drawn("/r/notes.txt", "x".repeat(900), { wrap: true }).states[0].options.soft_wrap, true);
assert.equal(drawn("/r/notes.txt", "x".repeat(900), { wrap: true }).states[0].options.language, "txt");
assert.equal(drawn("/r/core/reap.go", "package main\n").states[0].options.soft_wrap, false);
assert.equal(drawn("/r/big.go", "a".repeat(MAX + 1), { wrap: true }).states[0].options.value, "a".repeat(MAX) + "\n… (truncated)");

// An image is drawn from inside the app's folder, and nowhere else: then the pane says so.
{
  const { view, root, states } = drawn("/home/u/.config/herdr-app/mods/x/logo.png", undefined, { wrap: true });
  assert.equal(view.kind, "image");
  assert.equal(states.length, 0, "an image makes no editor");
  assert.deepEqual(tree(root).filter((x) => x.name === "image").map((x) => x.args), [["mods/x/logo.png"]]);
  // A pane that made the app a copy says where it is (Files, picture.js).
  const copy = drawn("/home/u/repo/logo.png", undefined, { src: "cache/foreman-files/1-2.png" });
  assert.deepEqual(tree(copy.root).filter((x) => x.name === "image").map((x) => x.args), [["cache/foreman-files/1-2.png"]]);
  const far = drawn("/home/u/repo/logo.png", undefined);
  assert.equal(far.view.kind, "image");
  assert.ok(!names(far.root).includes("image") && !names(far.root).includes("Editor"));
  assert.match(said(far.root), /only from inside \/home\/u\/\.config\/herdr-app\//);
}

// A binary file and a file that is gone are one line each: no editor, no markdown.
for (const [path, text, note] of [["/r/a.out", "\x7fELF\0", /Binary file/], ["/r/doc.md", "#\0", /Binary file/], ["/r/gone.go", null, /no longer available/]]) {
  const { root, states } = drawn(path, text, { wrap: true });
  assert.equal(states.length, 0, `${path} makes no editor`);
  assert.deepEqual(names(root), ["div"], `${path} is one line`);
  assert.match(said(root), note);
}

// The Files panel itself (main.js): a click on a file opens it through that one dispatch, with long lines wrapped.
const { default: Files } = await import("./main.js");
// Every stub answers at once, so a few turns of the event loop settle all the panel started; its folder watch never ends, by design.
const turn = () => new Promise((done) => setImmediate(done));
const settle = async () => { for (let i = 0; i < 4; i++) await turn(); };
async function panel({ folder = "/r", machine = null, open } = {}) {
  app.spaces = [{ active: true, id: "s1", folder, machine }];
  app.props = open ? { open } : {};
  const cx = { timer: { every() {} }, spawn: (fn) => { fn(cx); }, notify() {}, sleep: turn };
  const files = new Files();
  app.reads.length = 0;
  files.init({}, cx);
  // Nothing is read inside `init`, nor in what it leaves queued: the app does not answer a read started there (main.js).
  for (let i = 0; i < 20; i++) await null;
  assert.deepEqual(app.reads, [], "no file is read inside init");
  await settle();
  return { files, cx, click: async (path) => { files.show(path, cx); await settle(); return files.render(cx); } };
}
app.files = { "/r/CLAUDE.md": "# Rules\n\n| a | b |\n| --- | --- |\n", "/r/core/reap.go": "package main\n", "/r/notes.txt": "plain",
  "/r/a.out": "\x7fELF\0", "/r/docs/icon.svg": "<svg/>", "/r/docs/shot.png": "\x89PNG\0" };
{
  const p = await panel();
  const tree0 = p.files.render(p.cx);
  assert.ok(said(tree0).includes("CLAUDE.md") && names(tree0).includes("svg"), "with no file open the panel is the tree");
  assert.ok(!said(tree0).includes("←"), "and has no back arrow");

  const md = await p.click("CLAUDE.md");
  assert.ok(names(md).includes("TextView.markdown") && !names(md).includes("Editor"), "Files renders markdown");
  assert.equal(p.files.view.kind, "markdown");
  assert.ok(said(md).includes("←") && said(md).includes("Files"), "the header keeps its back arrow and its title");
  assert.ok(!names(md).includes("svg"), "the tree is not drawn under an open file");

  const before = made.states.length, go = await p.click("core/reap.go");
  assert.equal(p.files.view.kind, "code");
  assert.ok(names(go).includes("Editor") && !names(go).includes("TextView.markdown"), "Files shows code in the editor");
  assert.deepEqual([made.states.length - before, made.states.at(-1).options.language, made.states.at(-1).options.soft_wrap], [1, "go", true],
    "one editor, in Go, with long lines wrapped");
  const released = made.released;
  await p.click("notes.txt");
  assert.equal(made.released, released + 1, "opening another file releases the last one's editor");
  assert.equal(made.states.at(-1).options.soft_wrap, true, "plain text wraps too");

  const bin = await p.click("a.out");
  assert.equal(p.files.view.kind, "binary");
  assert.match(said(bin), /Binary file/);
  assert.ok(!names(bin).includes("Editor") && !names(bin).includes("TextView.markdown"));

  // An image in the folder is drawn from its copy in the app's cache, and never read as text.
  app.reads.length = 0; app.copies.length = 0;
  for (const [path, src] of [["docs/shot.png", "cache/foreman-files/1234-56.png"], ["docs/icon.svg", "cache/foreman-files/1234-56.svg"]]) {
    const pic = await p.click(path);
    assert.equal(p.files.view.kind, "image");
    assert.deepEqual(tree(pic).filter((x) => x.name === "image").map((x) => x.args), [[src]], `${path} is drawn`);
    assert.ok(!names(pic).includes("Editor"));
  }
  assert.deepEqual([app.copies, app.reads], [["/r/docs/shot.png", "/r/docs/icon.svg"], []]);
  // One that cannot be copied (too large here) is shown like any other file, as the app's own Files shows it.
  app.copy = false;
  await p.click("docs/icon.svg");
  assert.deepEqual([p.files.view.kind, made.states.at(-1).options.value], ["code", "<svg/>"], "an SVG that cannot be drawn is its source");
  await p.click("docs/shot.png");
  assert.equal(p.files.view.kind, "binary", "a PNG that cannot be drawn is a binary file");
  app.copy = true;
  assert.equal(await p.click("gone.go").then(() => p.files.view.kind), "missing");

  // The back arrow's handler: show(null) drops the file and its editor.
  await p.click("core/reap.go");
  const live = made.released;
  p.files.show(null);
  assert.deepEqual([p.files.file, p.files.view, made.released], [null, null, live + 1]);
}
// An image inside the app's folder is drawn where it is: no copy, and never read as text.
{
  const p = await panel({ folder: "/home/u/.config/herdr-app" });
  app.reads.length = 0; app.copies.length = 0;
  assert.deepEqual(tree(await p.click("mods/x/logo.png")).filter((x) => x.name === "image").map((x) => x.args), [["mods/x/logo.png"]]);
  assert.deepEqual([app.reads, app.copies], [[], []]);
}
// On another machine the file is read there, and an image there is not copied here: it is shown as what it holds.
{
  app.files["/r/logo.svg"] = "<svg/>";
  const p = await panel({ machine: "box" });
  app.reads.length = 0; app.copies.length = 0;
  await p.click("CLAUDE.md");
  assert.deepEqual([p.files.view.kind, app.reads], ["markdown", [["/r/CLAUDE.md", "box"]]], "a remote file is read on its machine");
  await p.click("logo.svg");
  assert.deepEqual([p.files.view.kind, app.copies], ["code", []]);
}
// A layout block can name the file to show first (`props.open`): once, when the panel first has a folder.
{
  const p = await panel({ open: "core/reap.go" });
  assert.deepEqual([p.files.file, p.files.view?.kind, p.files.opening], ["core/reap.go", "code", null]);
  assert.deepEqual(app.reads, [["/r/core/reap.go", null]], "read once, a turn after init");
  assert.equal((await panel()).files.file, null, "and with no `open` the panel starts on the tree");
}
// Another mod asks for a file (foreman-paths: the picker of the paths on a terminal's screen): shared "foreman.files.open".
// The path is absolute and may be outside the folder; a file that is gone is said, never an empty panel.
{
  app.files["/elsewhere/notes.md"] = "# Outside\n";
  // Asked before the panel started (it was hidden, so not loaded): taken at start, a turn later.
  app.shared = { "foreman.files.open": { path: "/elsewhere/notes.md", at: Date.now() } };
  const p = await panel();
  assert.equal(p.files.file, "/elsewhere/notes.md", "a fresh request is opened when the panel starts");
  assert.equal(p.files.view?.kind, "markdown");
  assert.deepEqual(app.reads.at(-1), ["/elsewhere/notes.md", null], "read where it is, not under the folder");
  assert.ok(said(p.files.render(p.cx)).includes("Outside"));
  // Asked while the panel is loaded: taken on its `open` command, once.
  app.shared = { "foreman.files.open": { path: "/elsewhere/gone.md", at: Date.now() + 1 } };
  app.command("open"); await settle();
  assert.equal(p.files.file, "/elsewhere/gone.md");
  assert.match(said(p.files.render(p.cx)), /No such file: \/elsewhere\/gone\.md/, "a file that is gone is said");
  p.files.show(null);
  app.command("open"); await settle();
  assert.equal(p.files.file, null, "a request is taken once");
  // The app keeps shared values across restarts: an old request never reopens a file.
  app.shared = { "foreman.files.open": { path: "/elsewhere/notes.md", at: Date.now() - 60000 } };
  const later = await panel();
  assert.equal(later.files.file, null, "a stale request is ignored");
  assert.ok(said(later.files.render(later.cx)).includes("CLAUDE.md"), "and the panel is the tree");
  app.shared = {};
}

console.log("fileview: markdown, code, plain text, image, binary and missing are each drawn their own way, in the viewer and in Files");
