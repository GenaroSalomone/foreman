// A Ctrl/Cmd-click on a `file:` link in a terminal (an OSC 8 link such as `[CLAUDE.md](file:///abs/CLAUDE.md)`) opens that file
// in this mod's Files panel, drawn as Files draws any file. The app's link hook (herdr-app >= 0.1.17, mod.json `link_handlers`,
// a layout's root `link_handlers`) calls handleLink; the panel itself is main.js, asked the way foreman-paths asks it:
// shared(OPEN) names the file, the panel is revealed, and its `open` command takes the request.
// Plain printed paths the app verified on this machine open there too. URLs, remote paths and unverified
// printed paths keep the app's own opener.
import { layout, notify, run, setShared } from "herdr";

const FILES = "foreman-files", OPEN = "foreman.files.open";

// The steps that bring the block showing `mod` into sight: show a hidden node, select the tab of a stack on the way.
// The same walk as `reveal` in foreman-paths/paths.js (the app refuses an import from another mod's folder; link.test.mjs holds them equal).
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

export function handleLink({ link, source }) {
  if (link.kind !== "file" || source.machine) return "pass";
  const fileLink = /^file:/i.test(link.raw);
  // `path` is null when the app cannot verify the file here: a file that does not exist, or one on another machine.
  if (!link.path) {
    if (!fileLink || source.machine) return "pass";
    notify({ title: "Cannot open link", body: `No such file: ${link.raw}`, level: "error" });
    return "handled";
  }
  setShared(OPEN, { path: link.path, at: Date.now() });
  for (const step of reveal(layout(), FILES)) run(step.command, step.args);
  run(`${FILES}.open`);
  return "handled";
}
