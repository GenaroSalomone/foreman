// "Grouped by space": inside each space group the brainer comes first and its executors follow, each side
// in the order it already had. Imports nothing from the app, so group.test.mjs runs it under plain node.

// The members of one group, brainers first; `isBrainer(member)` says which.
export function brainerFirst(members, isBrainer) {
  return [...members.filter(isBrainer), ...members.filter((m) => !isBrainer(m))];
}

// The brainer whose row stands for its space (a drawn group puts it first), or null: the group then keeps its header.
export const leadOf = (g, isBrainer) => (g.brainerFirst && g.members.length > 0 && isBrainer(g.members[0]) ? g.members[0] : null);

// A group's fold, kept across restarts: the set of folded group ids as the stored JSON, tolerant of anything else.
export const foldedFrom = (text) => {
  try {
    const v = JSON.parse(text ?? "[]");
    return new Set(Array.isArray(v) ? v.filter((x) => typeof x === "string") : []);
  } catch {
    return new Set();
  }
};
export const foldedText = (set) => JSON.stringify([...set].sort());

// The agents of the Spaces list's tab: `orgs` ({ spaceId: org }) and `tab` are what foreman-spaces keeps in shared state, `spaceOf(agent)` its
// space's id. When Spaces is present it publishes its tab even before its map is ready: don't guess what belongs to it.
// A standalone Agents view (neither tab nor map) still lists all agents.
export function inTab(agents, orgs, tab, spaceOf) {
  if (!orgs) return tab == null ? agents : [];
  return agents.filter((a) => orgs[spaceOf(a)] === (tab ?? "personal"));
}
