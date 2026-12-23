// The Spaces list's two tabs, as pure functions (org.test.mjs): which org a space belongs to, which rows a tab shows, which tab a space
// opens. main.js only reads projects.json and wires the tabs to these.

export const TABS = Object.freeze([{ org: "personal", label: "Personal" }, { org: "work", label: "Work" }]);

// Two views of projects.json: the Agents list needs space names; a cockpit snapshot names its lane.
// A lane's org is "personal" or anything else, which is Work. When no lane declares one, nothing is filtered: every lane is Personal.
export function orgMaps(text) {
  let lanes;
  try { lanes = JSON.parse(text)?.lanes; } catch { return null; }
  if (!lanes || typeof lanes !== "object" || Array.isArray(lanes)) return null;
  const entries = Object.entries(lanes);
  if (entries.some(([, lane]) => !lane || typeof lane !== "object" || Array.isArray(lane) ||
    (lane.org !== undefined && typeof lane.org !== "string") || (lane.space !== undefined && typeof lane.space !== "string"))) return null;
  const declared = entries.some(([, lane]) => lane.org !== undefined);
  const scoped = declared
    ? entries.filter(([, lane]) => lane.org !== undefined).map(([name, lane]) => [name, { ...lane, org: lane.org === TABS[0].org ? TABS[0].org : TABS[1].org }])
    : entries.map(([name]) => [name, { org: TABS[0].org }]);
  const any = !declared && entries.length > 0 ? { "*": TABS[0].org } : {}; // "*": every row of the list, lane or not
  return {
    lanes: Object.fromEntries(scoped.map(([name, lane]) => [name, lane.org])),
    spaces: { ...any, ...Object.fromEntries(scoped.filter(([, lane]) => typeof lane.space === "string").map(([, lane]) => [lane.space, lane.org])) },
  };
}
export const orgsOf = (text) => orgMaps(text)?.spaces ?? null;

// The org of each of `rows` (ordered() rows, `{ w, tree }`): its lane's, by space name. A worktree row (tree) is named after its branch,
// not a lane's space, so it is its checkout's, the row above it.
export function rowOrgs(rows, map) {
  let parent;
  return rows.map((r) => {
    const own = map[r.w.name] ?? map["*"];
    if (!r.tree) parent = own;
    return r.tree ? own ?? parent : own;
  });
}

export function visible(rows, org, map) {
  const orgs = rowOrgs(rows, map);
  return rows.filter((_r, i) => orgs[i] === org);
}

// The org of space `id` among `rows`: the tab it opens in (undefined when the rows have no such space).
export const orgOf = (rows, id, map) => rowOrgs(rows, map)[rows.findIndex((r) => r.w.id === id)];

// What the Agents list filters by (shared "foreman.spaces.orgs"): { <space id>: <org> } for every row that has one. A mod cannot import
// another's file, and only this list knows which space is a worktree (git), so it publishes the answer instead of the rule.
export function spaceOrgs(rows, map) {
  const orgs = rowOrgs(rows, map);
  return Object.fromEntries(rows.flatMap((r, i) => (orgs[i] ? [[r.w.id, orgs[i]]] : [])));
}
