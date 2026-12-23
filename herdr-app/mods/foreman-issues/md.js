// An issue's markdown as blocks the panel can style, and GitHub's label colors as chips.
// Inline marks (bold, links, `code`) stay with TextView.markdown, one block at a time.

/** A pipe-table row's cells: `| a | b |` or `a | b`; null when the line is not one (fewer than 2 cells). */
function cells(line) {
  const s = line.trim();
  const c = (s.startsWith("|") ? s.replace(/^\||\|$/g, "").split("|") : s.split(/\s\|\s/)).map((x) => x.trim());
  return c.length >= 2 ? c : null;
}

/** Blocks: h {level,text} · p {text} · code {lang,text} · quote {text} · list {ordered,items} · table {head,rows} · hr. */
export function parseBlocks(src) {
  const lines = String(src ?? "").replace(/\r\n?/g, "\n").split("\n");
  const out = [];
  let para = [];
  const flush = () => { if (para.length) out.push({ t: "p", text: para.join("\n") }); para = []; };
  // YAML front matter (a brief's `kind:`, `requested_by:` …) is data, one key per line: drawn as a yaml block, never a paragraph.
  let start = 0;
  if (lines[0] === "---") {
    const end = lines.indexOf("---", 1);
    if (end > 0) { out.push({ t: "code", lang: "yaml", text: lines.slice(1, end).join("\n") }); start = end + 1; }
  }
  for (let i = start; i < lines.length; i++) {
    const line = lines[i];
    let m;
    if ((m = /^\s*(`{3,}|~{3,})\s*([\w+#.-]*)/.exec(line))) {
      flush();
      const body = [];
      // An unclosed fence runs to the end, as GitHub draws it.
      for (i++; i < lines.length && !lines[i].trim().startsWith(m[1]); i++) body.push(lines[i]);
      out.push({ t: "code", lang: m[2], text: body.join("\n") });
    } else if ((m = /^ {0,3}(#{1,6})\s+(.*?)\s*#*\s*$/.exec(line))) {
      flush();
      out.push({ t: "h", level: m[1].length, text: m[2] });
    } else if (/^ {0,3}([-*_])( *\1){2,}\s*$/.test(line)) {
      flush();
      out.push({ t: "hr" });
    } else if (/^\s*>/.test(line)) {
      flush();
      const q = [];
      for (; i < lines.length && /^\s*>/.test(lines[i]); i++) q.push(lines[i].replace(/^\s*> ?/, ""));
      i--;
      out.push({ t: "quote", text: q.join("\n") });
    } else if ((m = /^\s*(?:([-*+])|(\d+)[.)])\s+(.*)$/.exec(line))) {
      flush();
      const ordered = m[2] !== undefined, items = [];
      for (; i < lines.length && (m = /^\s*(?:[-*+]|\d+[.)])\s+(.*)$/.exec(lines[i])); i++) items.push(m[1]);
      i--;
      out.push({ t: "list", ordered, items });
    } else if ((m = cells(line))) {
      // A run of ≥2 lines with one cell count is a table; a GFM `---|---` row is dropped, the first row is the head.
      const n = m.length, run = [];
      for (let j = i, c; j < lines.length && (c = cells(lines[j])) && c.length === n; j++) run.push(c);
      const rows = run.filter((c, k) => !(k === 1 && c.every((x) => /^:?-+:?$/.test(x))));
      if (rows.length < 2) { para.push(line); continue; }
      flush();
      out.push({ t: "table", head: rows[0], rows: rows.slice(1) });
      i += run.length - 1;
    } else if (line.trim() === "") flush();
    else para.push(line);
  }
  flush();
  return out;
}

/** A label chip's colors from GitHub's own `color` (6 hex digits): text, fill, outline. */
export function chip(color) {
  const hex = /^[0-9a-fA-F]{6}$/.test(String(color)) ? `#${color}` : null;
  return hex ? { fg: hex, bg: `${hex}22`, line: `${hex}66` } : null;
}
