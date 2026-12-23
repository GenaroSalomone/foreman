// A Ctrl/Cmd-click on a terminal link reaches Files: link.js's handleLink. Run: node link.test.mjs (setup/tests/1272 runs every mod's test).
// The app's `herdr` module does not exist under node: each call is recorded here instead.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { register } from "node:module";
import { reveal as pathsReveal } from "../foreman-paths/paths.js";

const calls = [];
globalThis.__app = { calls, layout: null };
const stub = "data:text/javascript," + encodeURIComponent("const g = globalThis.__app;"
  + "export const layout = () => g.layout; export const run = (...a) => { g.calls.push(['run', ...a]); return null; };"
  + "export const setShared = (...a) => { g.calls.push(['setShared', ...a]); return null; };"
  + "export const notify = (n) => { g.calls.push(['notify', n]); return 'n1'; };");
register("data:text/javascript," + encodeURIComponent(`export async function resolve(spec, context, next) { return spec === "herdr" ? { url: ${JSON.stringify(stub)}, shortCircuit: true } : next(spec, context); }`));
const { handleLink, reveal } = await import("./link.js");

const layoutOf = (name) => JSON.parse(readFileSync(new URL(`../../layouts/${name}.json`, import.meta.url), "utf8"));
const local = { terminal: "t1", machine: null }, remote = { terminal: "t1", machine: "peer" };
const click = (link, source = local) => { calls.length = 0; return handleLink({ link, source }); };
const file = (raw, path) => ({ kind: "file", raw, path });

// A file: link to a file that exists: Files is asked for that path, shown, and told to open it; the click is taken.
{
  globalThis.__app.layout = layoutOf("foreman");
  const before = Date.now();
  assert.equal(click(file("file:///r/CLAUDE.md", "/r/CLAUDE.md")), "handled");
  const [asked, ...rest] = calls;
  assert.deepEqual(asked.slice(0, 2), ["setShared", "foreman.files.open"]);
  assert.equal(asked[2].path, "/r/CLAUDE.md");
  assert.ok(asked[2].at >= before && asked[2].at <= Date.now(), "the request is stamped now: Files takes only a fresh one");
  assert.deepEqual(rest.at(-1), ["run", "foreman-files.open"], "the last step is Files' own open command");
  assert.deepEqual(rest.slice(0, -1).map(([kind]) => kind), rest.slice(0, -1).map(() => "run"));
  assert.deepEqual(rest.slice(0, -1).map(([, name, args]) => ({ command: name, args })), pathsReveal(layoutOf("foreman"), "foreman-files"),
    "the panel is revealed the way the paths picker reveals it");
  assert.ok(!calls.some(([kind]) => kind === "notify"), "no message when the file opens");
}

// The same walk as foreman-paths's: on every layout that carries the panel, and on a hidden node inside a stack.
for (const name of ["foreman", "foreman-d", "foreman-g"]) {
  const tree = layoutOf(name);
  assert.deepEqual(reveal(tree, "foreman-files"), pathsReveal(tree, "foreman-files"), name);
  assert.deepEqual(tree.link_handlers, ["foreman-files"], `${name} asks the app to send file links to foreman-files`);
}
{
  const tree = { id: "root", type: "row", children: [{ id: "tabs", type: "stack", children: [{ id: "a", type: "block", content: { mod: "x" } },
    { id: "box", type: "column", hidden: true, children: [{ id: "b", type: "block", content: { mod: "foreman-files" } }] }] }] };
  assert.deepEqual(reveal(tree, "foreman-files"), [{ command: "layout.select", args: { stack: "tabs", child: "box" } }, { command: "layout.show", args: { id: "box" } }]);
  assert.deepEqual(reveal(tree, "nope"), []);
}

// A file: link the app cannot find here: a message that names the link, and no request to Files. Never silent.
{
  assert.equal(click(file("file:///r/gone.md", null)), "handled");
  assert.deepEqual(calls.map(([kind]) => kind), ["notify"]);
  assert.equal(calls[0][1].level, "error");
  assert.match(calls[0][1].body, /No such file: file:\/\/\/r\/gone\.md/);
}

// file://localhost/<abs> is a file: link too (review R3: a mutant narrowing the test to `file:///` survived without this case).
assert.equal(click(file("file://localhost/r/CLAUDE.md", "/r/CLAUDE.md")), "handled", "file://localhost/ is a local file: link");
assert.equal(calls[0][2].path, "/r/CLAUDE.md");

// A plain printed absolute path the app verified opens in Files too.
assert.equal(click(file("/r/bin/done-invoker", "/r/bin/done-invoker")), "handled", "a verified printed path");
assert.equal(calls[0][2].path, "/r/bin/done-invoker");

// Everything else keeps the app's own opener.
assert.equal(click({ kind: "url", raw: "https://example.com/a.md", url: "https://example.com/a.md" }), "pass", "an http(s) link");
assert.equal(click(file("/r/gone.md", null)), "pass", "a printed path the app could not verify keeps the app's opener");
assert.equal(click(file("briefs/codex-rpc-check.md", "/brain/setup/briefs/codex-rpc-check.md")), "handled", "verified relative path");
assert.equal(calls[0][2].path, "/brain/setup/briefs/codex-rpc-check.md");
assert.equal(click(file("briefs/codex-rpc-check.md", "/other/briefs/codex-rpc-check.md")), "handled", "use app-resolved path from the source cwd");
assert.equal(calls[0][2].path, "/other/briefs/codex-rpc-check.md");
assert.equal(click(file("briefs/a b.md:12", "/brain/setup/briefs/a b.md")), "handled", "spaces and diagnostic suffix");
assert.equal(calls[0][2].path, "/brain/setup/briefs/a b.md");
assert.equal(click(file("briefs/missing.md", null)), "pass", "unverified relative path");
assert.equal(click(file("briefs/remote.md", null), remote), "pass", "remote relative path");
assert.equal(click(file("briefs/remote.md", "/unexpected/path"), remote), "pass", "never open a remote source locally even with a path");
assert.equal(click(file("file://peer/r/x.md", null), remote), "pass", "a file on another machine cannot be checked here");
assert.deepEqual(calls, [], "a pass touches nothing");

// The mod asks the app for file links only, whatever their path.
const rules = JSON.parse(readFileSync(new URL("./mod.json", import.meta.url), "utf8")).link_handlers;
assert.deepEqual(rules.map((r) => r.kind), ["file"]);
assert.ok(new RegExp(rules[0].pattern).test("/Users/x/core/reap.go") && new RegExp(rules[0].pattern).test("/r/logo.png"));
assert.ok(new RegExp(rules[0].pattern).test("briefs/codex-rpc-check.md"), "relative file paths reach the handler");
console.log("link.test.mjs ok");
