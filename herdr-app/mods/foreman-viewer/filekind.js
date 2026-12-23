// What a file is, for a pane that shows one: its kind decides how fileview.js draws it. Nothing here
// touches the app, so it runs under plain node (foreman-files/fileview.test.mjs). The same file sits
// in the viewer and in Files, because the app refuses an import from outside a mod's folder: edit
// one, copy it to the other — setup/tests/1277 fails while the copies differ.

const IMAGE = new Set(["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "svg"]);
const MARKDOWN = new Set(["md", "markdown", "mdown"]);
// The editor's own language names where a file extension is not one.
const LANG = { ts: "js", tsx: "js", mts: "js", cts: "js", jsx: "js", mjs: "js", cjs: "js", toml: "yaml", jsonc: "json",
  sh: "bash", zsh: "bash", yml: "yaml", svelte: "html", vue: "html" };
/** Text beyond this many characters is cut, with a note. */
export const MAX = 400000;

// A file with no extension has no language: the editor then draws plain text.
export const ext = (path) => {
  const name = String(path).split("/").pop();
  return (name.includes(".") ? name.split(".").pop() : name).toLowerCase();
};

/** An image is told by its name alone: it is drawn, never read as text. */
export const isImage = (path) => String(path).split("/").pop().includes(".") && IMAGE.has(ext(path));

/** `markdown`, `code` (plain text too), `image`, `binary` or `missing`. `text` is what readTextFile gave:
 *  null for a file that is gone or over the 1 MiB the app reads; a NUL byte means it is not text.
 *  `images: false` is for an image that cannot be drawn where it is: it is then judged by its text,
 *  like any other file (an SVG is its source, a PNG is binary). */
export function fileKind(path, text, { images = true } = {}) {
  if (images && isImage(path)) return "image";
  if (text === null || text === undefined) return "missing";
  if (text.includes("\0")) return "binary";
  return MARKDOWN.has(ext(path)) ? "markdown" : "code";
}

/** The editor's language for a file: its extension, or the editor's name for it. */
export const language = (path) => LANG[ext(path)] ?? ext(path);

export const clip = (text) => (text.length > MAX ? text.slice(0, MAX) + "\n… (truncated)" : text);

/** The app draws images only from its own folder, by a path relative to it: that path, or null for a file elsewhere. */
export function imageSrc(path, appHome) {
  const root = String(appHome).replace(/\/+$/, "") + "/";
  return String(path).startsWith(root) ? String(path).slice(root.length) : null;
}
