// Installed Pi components, no terminal host or model calls. Run with node setup/pi/test-quiet-boundaries.mjs.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, realpathSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { stripVTControlCharacters } from "node:util";

process.env.PI_IMAGE_PROTOCOL = "kitty";
process.env.PI_OFFLINE = "1";
const cli = realpathSync(execFileSync("which", [process.env.PI_BIN || "pi"], { encoding: "utf8" }).trim());
const dist = dirname(cli).endsWith("/bundle") ? dirname(dirname(cli)) : dirname(cli);
const { DefaultResourceLoader, ToolExecutionComponent, initTheme } = await import(pathToFileURL(join(dist, "index.js")));
const root = mkdtempSync(join(tmpdir(), "pi-quiet-boundaries-"));
try {
  const path = process.argv[2] || fileURLToPath(new URL("./quiet-transcript.ts", import.meta.url));
  const loader = new DefaultResourceLoader({ cwd: root, agentDir: root, noExtensions: true,
    noSkills: true, noContextFiles: true, additionalExtensionPaths: [path] });
  await loader.reload();
  const { extensions, errors } = loader.getExtensions();
  assert.deepEqual(errors, []);
  const [resolve] = extensions.flatMap(ext => ext.toolRenderers ?? []);
  assert(resolve, "Pi loaded the quiet tool renderer");
  initTheme("dark");
  const make = (name, id, renderers = resolve(name, () => ({}))) =>
    new ToolExecutionComponent(name, id, {}, { outputPad: 1 }, renderers, { requestRender() {} }, root);
  const failures = [];
  function verify(name, check) {
    try { check(); } catch (err) { failures.push(`${name}: ${err.message}`); }
  }
  const image = { type: "image", mimeType: "image/png",
    data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+yK5kAAAAASUVORK5CYII=" };
  const graphics = rows => rows.some(line => line.includes("\x1b_G"));
  verify("Kitty", () => {
    const component = make("draw", "img");
    const result = { content: [image], isError: false };
    component.updateResult(result);
    const collapsed = component.render(26);
    component.setExpanded(true);
    const expanded = component.render(26);
    component.setExpanded(false);
    const recollapsed = component.render(26);
    const native = make("draw", "native", {});
    native.updateResult(result);
    const summary = `PNG collapsed=${graphics(collapsed)} (${collapsed.length} rows), expanded=${graphics(expanded)}, recollapsed=${graphics(recollapsed)}, native=${graphics(native.render(26))}`;
    console.log(summary);
    assert(graphics(expanded) && graphics(native.render(26)), "graphics-capable control and expanded image must paint");
    assert(!graphics(collapsed) && !graphics(recollapsed) && collapsed.filter(Boolean).length === 1, summary);
    assert.deepEqual(result.content, [image], "original stored payload remains intact");
  });
  verify("narrow MCP error", () => {
    const component = make("mcp__context7__query-docs", "err");
    component.updateResult({ content: [{ type: "text", text: "BAD-PAGE: missing document\nSECOND LINE" }], isError: true });
    const rows = component.render(26).map(stripVTControlCharacters).filter(line => line.trim());
    console.log(`MCP error at 26: ${JSON.stringify(rows)}`);
    assert.equal(rows.length, 1);
    assert.match(rows[0], /err .*BAD-PAGE/);
    assert(rows[0].trimEnd().length <= 26);
    component.setExpanded(true);
    assert(component.render(100).map(stripVTControlCharacters).some(line => line.includes("BAD-PAGE: missing document")));
  });
  assert.deepEqual(failures, []);
} finally {
  rmSync(root, { recursive: true, force: true });
}
