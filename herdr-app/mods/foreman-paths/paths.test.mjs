// The paths the Files panel's "paths on screen" picker lists, from a terminal's screen text.
// Run: node paths.test.mjs (setup/tests/1272 runs it). paths.js is pure: the disk is the `exists` set.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { MAX_PATHS, absolute, asked, candidates, reveal, rows } from "./paths.js";

const cwd = "/w/repo/pkg", root = "/w/repo", home = "/Users/g";
const at = { bases: [cwd, root], home };
const pick = (text, files) => rows(candidates(text, at), new Set(files), { cwd, home });
const paths = (text, files) => pick(text, files).map((r) => r.path);

// The three shapes of the brief: a file:// link, a bare absolute path, one relative to the terminal's cwd.
const screen = [
  "see file:///w/docs/arch%20one.md for the plan",
  "wrote /w/out/report.txt.",
  "edited src/main.go:12",
  "$ ",
].join("\n");
const disk = ["/w/docs/arch one.md", "/w/out/report.txt", "/w/repo/pkg/src/main.go"];
assert.deepEqual(pick(screen, disk), [
  { path: "/w/repo/pkg/src/main.go", line: "12", label: "src/main.go:12", missing: false },
  { path: "/w/out/report.txt", line: "", label: "/w/out/report.txt", missing: false },
  { path: "/w/docs/arch one.md", line: "", label: "/w/docs/arch one.md", missing: false },
], "newest first: the last line printed is the first row; the URL is decoded; the trailing dot and :12 are not the name");

// Deduped: one row per file, at the place of its LAST mention.
assert.deepEqual(paths("a.md\nsrc/main.go\n./a.md\n/w/repo/pkg/a.md:3", ["/w/repo/pkg/a.md", "/w/repo/pkg/src/main.go"]),
  ["/w/repo/pkg/a.md", "/w/repo/pkg/src/main.go"]);
assert.equal(pick("a.md\na.md:7", ["/w/repo/pkg/a.md"])[0].line, "7", "the row carries the newest mention's line");

// Relative: the cwd first, then the git root; `..` is folded; a bare name counts only when it is a file.
assert.deepEqual(paths("pkg/x.go", ["/w/repo/pkg/x.go"]), ["/w/repo/pkg/x.go"], "not in the cwd (pkg/pkg/x.go): read against the git root");
assert.deepEqual(paths("x.go", ["/w/repo/pkg/x.go", "/w/repo/x.go"]), ["/w/repo/pkg/x.go"], "the cwd wins over the root");
assert.deepEqual(paths("../README.md", ["/w/repo/README.md"]), ["/w/repo/README.md"]);
assert.deepEqual(paths("the quick brown fox and/or 11/12", []), [], "words that name no file are not paths");
assert.equal(absolute("a/./b/../c", "/x/y/"), "/x/y/a/c");

// The other spellings ide-view's picker reads.
assert.deepEqual(paths("~/notes.md", ["/Users/g/notes.md"]), ["/Users/g/notes.md"]);
assert.equal(pick("~/notes.md", ["/Users/g/notes.md"])[0].label, "~/notes.md");
assert.deepEqual(paths("--- a/x.go\n+++ b/x.go", ["/w/repo/pkg/x.go"]), ["/w/repo/pkg/x.go"], "a diff's a/ and b/");
assert.deepEqual(paths("@x.go, (x.go) `x.go` out=x.go x.go#L4", ["/w/repo/pkg/x.go"]), ["/w/repo/pkg/x.go"]);
for (const spelled of ["@x.go", "x.go,", "x.go.", "(x.go)", "`x.go`", "out=x.go", "x.go:"]) assert.deepEqual(paths(spelled, ["/w/repo/pkg/x.go"]), ["/w/repo/pkg/x.go"], spelled);
assert.equal(pick("x.go#L4-L9", ["/w/repo/pkg/x.go"])[0].line, "4");
assert.equal(pick("x.go:12:5", ["/w/repo/pkg/x.go"])[0].line, "12");
assert.deepEqual(pick("odd:12", ["/w/repo/pkg/odd:12", "/w/repo/pkg/odd"])[0], { path: "/w/repo/pkg/odd:12", line: "", label: "odd:12", missing: false },
  "a name that really ends in :12 wins over the line reading");
assert.deepEqual(paths("file://localhost/w/a.md", ["/w/a.md"]), ["/w/a.md"]);
assert.deepEqual(paths("https://example.com/w/a.md http://x/y", ["/w/a.md"]), [], "http(s) is the app's, not a file");
assert.deepEqual(paths("│ x.go │ ⏺ x.go", ["/w/repo/pkg/x.go"]), ["/w/repo/pkg/x.go"], "a TUI's box drawing ends a token");

// A file:// link to a file that is gone is still a row, marked: choosing it says so. A bare path to nothing is no row.
assert.deepEqual(pick("file:///w/gone.md and /w/also-gone.md", []), [{ path: "/w/gone.md", line: "", label: "/w/gone.md", missing: true }]);

// A link prints its text, not its target: `[CLAUDE.md](file:///w/docs/CLAUDE.md)` is `CLAUDE.md` on the screen. In the
// cwd or the root it is that file; elsewhere it is the newest path on the screen with that name (a tool header).
assert.deepEqual(pick("⏺ Read(/w/docs/CLAUDE.md)\n⏺ Update(/w/other/CLAUDE.md)\nsee CLAUDE.md", ["/w/docs/CLAUDE.md", "/w/other/CLAUDE.md"]),
  [{ path: "/w/other/CLAUDE.md", line: "", label: "/w/other/CLAUDE.md", missing: false }, { path: "/w/docs/CLAUDE.md", line: "", label: "/w/docs/CLAUDE.md", missing: false }],
  "the bare name is the newest header's file, and its row moves to the top");
assert.deepEqual(paths("Read(/w/docs/CLAUDE.md)\nCLAUDE.md", ["/w/docs/CLAUDE.md", "/w/repo/pkg/CLAUDE.md"]), ["/w/repo/pkg/CLAUDE.md", "/w/docs/CLAUDE.md"], "the cwd's own file wins over a header");
assert.deepEqual(pick("Read(/w/docs/a.md)\na.md:9", ["/w/docs/a.md"])[0], { path: "/w/docs/a.md", line: "9", label: "/w/docs/a.md:9", missing: false });
assert.deepEqual(paths("Read(/w/docs/a.md)\nb.md docs", ["/w/docs/a.md"]), ["/w/docs/a.md"], "a name no path on the screen ends in is not reached");

// What the disk is asked: every reading once, bounded.
assert.deepEqual(asked(candidates("x.go:3 x.go:3", at)), ["/w/repo/pkg/x.go:3", "/w/repo/x.go:3", "/w/repo/pkg/x.go", "/w/repo/x.go"]);
assert.equal(asked(candidates(Array.from({ length: 3000 }, (_, i) => `f${i}`).join(" "), at)).length, MAX_PATHS);
assert.deepEqual(candidates("", at), []);
assert.deepEqual(candidates(null, at), []);
assert.deepEqual(rows(candidates("rel.md /abs.md", { bases: [], home }), new Set(["/abs.md", "/rel.md"])).map((r) => r.path), ["/abs.md"], "no cwd known: a relative path is not guessed");

// Showing the panel: every layout hides Files behind the same two steps, and the walk reads them from the tree.
for (const name of ["foreman", "foreman-d", "foreman-g"]) {
  const tree = JSON.parse(readFileSync(new URL(`../../layouts/${name}.json`, import.meta.url), "utf8"));
  assert.deepEqual(reveal(tree, "foreman-files"), [
    { command: "layout.show", args: { id: "panel" } },
    { command: "layout.select", args: { stack: "panel-body", child: "files" } },
  ], name);
}
assert.deepEqual(reveal({ id: "root", type: "row", children: [{ id: "f", type: "block", content: { mod: "foreman-files" } }] }, "foreman-files"), [], "already in sight: nothing to run");
assert.deepEqual(reveal({ id: "root", type: "row", children: [] }, "foreman-files"), []);

console.log("ok paths");
