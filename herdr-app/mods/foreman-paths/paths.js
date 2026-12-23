// The file paths in a terminal's screen text, newest first: what the picker (main.js) lists. Pure: the caller reads the screen (`hc read`) and says which
// paths exist. The rules are those of the herdr TUI's ide-view picker (paths.py): absolute, ~/, relative to
// the terminal's cwd and then to its git root, a bare name in the cwd, file:// URLs, `path:line[:col]`,
// `path#L12`, `@path`, a diff's `a/path` and `b/path`, `key=path`, trailing punctuation. http(s) is left alone.
// `hc read` gives the text a link shows, never its OSC 8 target (measured, app 0.1.15; herdrdev/herdr-app#590): a
// link is found by what it prints. A link that prints only a file's name — `[CLAUDE.md](file:///abs/CLAUDE.md)` shows
// `CLAUDE.md` — is that file in the cwd or the git root, else the newest path on the same screen with that name
// (a tool header: `Read(/abs/CLAUDE.md)`). A name that is neither is not reached.

// A run of characters that can be part of a path; quotes, brackets, pipes and the box-drawing characters TUIs
// paint around text end a token.
const TOKEN = /[^\s"'`<>()\[\]{}|,;*?!$&^\\│┃─╭╮╰╯⎿⏺●]+/g;
const TRAIL = /[.:,;!?)\]}>'"`]+$/;
const LINE = /^(.*?)(?:#L(\d+)(?:C\d+)?(?:-L?\d+)?|:(\d+)(?:[-:]\d+)*)$/;
/** How many paths one screen may ask the disk about. */
export const MAX_PATHS = 2000;

/** `path` made absolute against `base`, with `.` and `..` folded. */
export function absolute(path, base) {
  const out = [];
  for (const part of (path.startsWith("/") ? path : `${base}/${path}`).split("/")) {
    if (part === "..") out.pop();
    else if (part && part !== ".") out.push(part);
  }
  return "/" + out.join("/");
}

function unescape(s) {
  try { return decodeURIComponent(s); } catch { return s; }
}

// The readings of one token, most literal first: { explicit, list: [{ path, line }] }. `explicit`: it was
// written as a file:// URL, so it names a file even when that file is gone.
function readings(token) {
  let t = token.replace(/^@+/, "").replace(TRAIL, "");
  if (t.includes("=") && !/^(\/|~|\.|file:)/.test(t)) t = t.slice(t.lastIndexOf("=") + 1);
  const explicit = t.startsWith("file://");
  if (explicit) t = unescape(t.slice(7)).replace(/^localhost(?=\/)/, "");
  if (!t || t.length > 4096 || /^https?:\/\//.test(t)) return { explicit, list: [] };
  const m = LINE.exec(t), list = [];
  // a name that really ends in :12 wins over the line reading
  for (const [raw, line] of [[t, ""], ...(m ? [[m[1], m[2] ?? m[3] ?? ""]] : [])]) {
    const path = raw.replace(TRAIL, "");
    if (!path) continue;
    list.push({ path, line });
    if (/^[ab]\//.test(path)) list.push({ path: path.slice(2), line });
  }
  return { explicit, list };
}

/**
 * Every token of `text` that may name a file, the last one printed first:
 * [{ explicit, names, readings: [{ path (absolute), line }] }]. `names`: the token read as a bare file name (no folder),
 * which `rows` may also find among the other paths of the screen. `bases`: the folders a relative path is read
 * against, in order (the terminal's cwd, then its git root). `home` expands `~`.
 */
export function candidates(text, { bases = [], home = "" } = {}) {
  const groups = [], tokens = String(text ?? "").match(TOKEN) ?? [];
  for (let i = tokens.length - 1; i >= 0; i--) {
    const { explicit, list } = readings(tokens[i]), out = [];
    for (const { path, line } of list) {
      const p = path === "~" || path.startsWith("~/") ? home + path.slice(1) : path;
      if (p.startsWith("/")) out.push({ path: absolute(p, "/"), line });
      else if (!explicit) for (const base of bases) if (base) out.push({ path: absolute(p, base), line });
    }
    const names = explicit ? [] : list.filter(({ path }) => !path.includes("/") && !["~", ".", ".."].includes(path));
    if (out.length || names.length) groups.push({ explicit, names, readings: out });
  }
  return groups;
}

/** The distinct paths `candidates` asks about, at most MAX_PATHS. */
export function asked(groups) {
  return [...new Set(groups.flatMap((g) => g.readings.map((r) => r.path)))].slice(0, MAX_PATHS);
}

function label(path, cwd, home) {
  const c = String(cwd ?? "").replace(/\/+$/, "");
  if (c && path.startsWith(c + "/")) return path.slice(c.length + 1);
  if (home && path.startsWith(home + "/")) return "~" + path.slice(home.length);
  return path;
}

/**
 * The picker's rows, newest first, one per file: [{ path, line, label, missing }]. A token is the first of
 * its readings that `exists` (a Set of absolute paths) holds; a file:// URL whose file is gone is still a
 * row, marked `missing`, so choosing it says so. A bare name that is no file by itself is the newest file on
 * the screen whose name it is. Anything else that names no file is not a path.
 */
export function rows(groups, exists, { cwd = "", home = "" } = {}) {
  const out = [], seen = new Set();
  const named = new Map(); // a file's name -> the newest path on the screen that ends in it
  for (const g of groups) {
    const r = g.readings.find((r) => exists.has(r.path)), name = r?.path.slice(r.path.lastIndexOf("/") + 1);
    if (r && r.path.includes("/", 1) && !named.has(name)) named.set(name, r.path);
  }
  for (const g of groups) {
    const hit = g.readings.find((r) => exists.has(r.path)) ?? (g.explicit ? g.readings[0] : null)
      ?? g.names.filter((n) => named.has(n.path)).map((n) => ({ path: named.get(n.path), line: n.line }))[0];
    if (!hit || seen.has(hit.path)) continue;
    seen.add(hit.path);
    out.push({ path: hit.path, line: hit.line, label: label(hit.path, cwd, home) + (hit.line ? `:${hit.line}` : ""), missing: !exists.has(hit.path) });
  }
  return out;
}

/**
 * What shows the block that draws `mod` in a layout tree: [{ command, args }] for `run`. A hidden node on
 * the way is shown, and a stack is told to show the child that leads there. [] when the layout has no such block.
 */
export function reveal(tree, mod) {
  const walk = (node, steps) => {
    if (!node || typeof node !== "object") return null;
    const here = node.hidden && node.id ? [...steps, { command: "layout.show", args: { id: node.id } }] : steps;
    if (node.content?.mod === mod) return here;
    for (const child of Array.isArray(node.children) ? node.children : []) {
      const found = walk(child, node.type === "stack" && node.id && child?.id ? [...here, { command: "layout.select", args: { stack: node.id, child: child.id } }] : here);
      if (found) return found;
    }
    return null;
  };
  return walk(tree, []) ?? [];
}
