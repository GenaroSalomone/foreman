// What the Issues panel says about its rows, decided once for every look: each fact is shown
// only where it tells rows apart. Plain functions, so rows.test.mjs runs them under node.

// How long ago, in one format from minutes to years (5d, 2mo, 1y): never a date beside a duration.
export function ago(iso, now = Date.now()) {
  const at = Date.parse(iso);
  if (!isFinite(at)) return "";
  const s = Math.max(0, (now - at) / 1000);
  if (s < 60) return "now";
  if (s < 3600) return `${Math.floor(s / 60)}m`;
  if (s < 86400) return `${Math.floor(s / 3600)}h`;
  const d = s / 86400;
  if (d < 30) return `${Math.floor(d)}d`;
  const mo = Math.floor(d / 30);
  return mo < 12 ? `${mo}mo` : `${Math.max(1, Math.floor(d / 365))}y`;
}

export function clock(date) {
  const pad = (n) => String(n).padStart(2, "0");
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

// owner/repo → the name a chip or a row shows: the repo alone, unless two owners share it.
export function repoLabels(repos) {
  const short = (r) => r.split("/").pop();
  return new Map(repos.map((r) => [r, repos.some((o) => o !== r && short(o) === short(r)) ? r : short(r)]));
}

// Under All repos, with more than one repo, the rows sit under one header per repo, in the chips' order,
// and no row names its repo; otherwise one group with no header (a chosen chip already names it).
// `labels`: repoLabels of the group's repos, built once per render.
export function byRepo(rows, repo, labels) {
  if (repo !== "all" || labels.size < 2) return [{ head: null, rows }];
  return [...labels].map(([r, name]) => ({ r, name, rows: rows.filter((i) => i.repository.nameWithOwner === r) }))
    .filter((g) => g.rows.length).map(({ name, rows }) => ({ head: { name, count: rows.length }, rows }));
}

// The #number column's width in px: the longest number's, so every title starts at one x.
// 8.5 px per character: measured, D's 12 px system face needs ~30 px for "#400" (7.5 px wrapped it).
export const numWidth = (rows) => Math.ceil(8.5 * (1 + Math.max(1, ...rows.map((i) => String(i.number).length))));

// Under Open or Closed every row has the filter's state; only Any mixes them.
export const showsState = (state) => state === "any";

// The header's count: only when it says something the Work/Personal pill does not.
export const headCount = ({ shown, inGroup, fetched, limit }) =>
  fetched >= limit ? `${shown} · first ${limit}` : shown !== inGroup ? String(shown) : null;

// An empty list says "Reading issues…" itself; the header says it only over rows already drawn.
export const headStatus = ({ busy, shown, loadedAt }) =>
  busy ? (shown ? "reading…" : null) : loadedAt ? `updated ${clock(loadedAt)}` : null;
