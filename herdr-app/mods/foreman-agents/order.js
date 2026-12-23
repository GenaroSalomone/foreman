import { brainerFirst, foldedFrom } from "./group.js";
import { sameMachine } from "./reorder.js";

// The order a user dragged the Agents list into, kept across restarts. Pure: plain node runs it (order.test.mjs).
//
// The stored order is ONE flat list of agent addresses (the display order after the last drag). A group draws its members by it:
// a member the list does not know (a new agent) goes after the known ones, in the order it already had; an address no agent
// has is simply never matched, and the next drag writes the list again from the agents that are there, so it drops out.

// The stored text, tolerant of anything else (a list of strings, no repeats): group.js's reader of the folded set, in the order stored.
export const orderFrom = (text) => [...foldedFrom(text)];
export const orderText = (ids) => JSON.stringify(ids);

// `members` (agents: `{ address }`) in the stored order; the unknown after them, each side in the order it came.
export function applyOrder(members, order) {
  if (order.length === 0) return members;
  const at = new Map(order.map((a, i) => [a, i]));
  const known = members.filter((m) => at.has(m.address)).sort((x, y) => at.get(x.address) - at.get(y.address));
  return [...known, ...members.filter((m) => !at.has(m.address))];
}

// The drag's vocabulary. A `view` is what main.js drew: `{ groups, spaces, isBrainer }`, `groups` in display order (each `{ id, space, brainerFirst,
// members }`, `space` the id of the space it IS, null for Pinned and the priority sections), `folded` (the Set of group ids drawn folded: no rows), `tails` (Map: a row's address -> the id of its last unfolded sub-row, when it has one) and
// `spaces` the app's list (`{ id, machine }`).
// What can be pressed or dropped on: an agent row (its address) and the header of a space group (the group's `id`; Pinned has no drag header).
// reorder.js's reducer is the gesture; it is given every one as a lane (no machine), and what a drop MEANS is decided here, by dropKind.
const groupOf = (groups, address) => groups.find((g) => g.members.some((m) => m.address === address));
const headerOf = (groups, id) => groups.find((g) => g.id === id);
// The group a header or a row stands for: what a drop on either lands on.
const targetOf = (groups, id) => headerOf(groups, id) ?? groupOf(groups, id);

// "Grouped by space": the space groups in the order of the Spaces list (Pinned first, a space the list does not know last, each side in the order it came).
export function placeGroups(groups, spaceIds) {
  const slot = (g) => {
    const i = spaceIds.indexOf(g.space);
    return g.space == null ? -1 : i < 0 ? spaceIds.length : i;
  };
  return [...groups].sort((a, b) => slot(a) - slot(b));
}

// Grouped by space, as main.js draws it: the groups in the Spaces list's order (`spaceIds`), each group's members in the order kept,
// the brainer first where the group says so.
export function arrange(groups, spaceIds, order, isBrainer) {
  return placeGroups(groups, spaceIds).map((g) => {
    const kept = applyOrder(g.members, order);
    return { ...g, members: g.brainerFirst ? brainerFirst(kept, isBrainer) : kept };
  });
}

// The sub-rows a row DRAWS: none while it is folded. The one rule behind the row's own sub-rows, the line under them (`tailsOf`) and the drop bar on them (`barOf`).
export const drawnSubs = (subs, folded) => (folded ? [] : subs);
// `tails` for the view: row address -> the id of its last drawn sub-row, for each row that draws any. `subsOf`: address -> its sub-rows (`{ t }`), `folded`: the Set of folded ids.
export const tailsOf = (rows, subsOf, folded) =>
  new Map(rows.flatMap((a) => {
    const subs = drawnSubs(subsOf.get(a.address) ?? [], folded.has(a.address));
    return subs.length ? [[a.address, `sub-${subs.at(-1).t.address}`]] : [];
  }));
// The insertion line a sub-row `s` of row `a` draws, or null. A pinned row's sub-rows never do: the same sub-agent is also drawn under its parent's own row, and `tails` only names that one (R2).
export const barOf = (line, a, s) => (!a.pinned && line?.id === `sub-${s.t.address}` ? line : null);

// The rows, in display order.
const rowIds = (groups) => groups.flatMap((g) => g.members.map((m) => m.address));
// Everything that takes part in a drag, in display order: each space group's header, then its rows. reorder.js's `release` wants it as `{ id }`
// and its `space.move` index counts these; a drag from one to another is the reducer's, its machine rule is not used.
const itemIds = (groups) => groups.flatMap((g) => [...(g.space == null ? [] : [g.id]), ...g.members.map((m) => m.address)]);
export const lanes = (groups) => itemIds(groups).map((id) => ({ id }));

// What dropping `from` on `to` does: "group" (a space header is dragged and dropped on another group's header or row: the dragged group, a space,
// goes to the target's slot: space.move, as the Spaces list sends it), "row" (an agent row on a row of its own group: it reorders there), "self"
// (the thing it started on: a click, not a move), or null (nothing: a row never leaves its group, Pinned and the priority sections stay as they
// are, a brainer stays first, a space on another machine is no target).
export function dropKind({ groups, spaces, isBrainer }, from, to) {
  const source = headerOf(groups, from);
  if (source) {
    const target = targetOf(groups, to);
    if (!target) return null;
    if (from === to) return "self";
    return target !== source && sameMachine(spaces, source.space, target.space) ? "group" : null; // an unknown space has no machine
  }
  const a = groupOf(groups, from), b = groupOf(groups, to);
  if (!a || !b) return null;
  if (from === to) return "self";
  if (a !== b) return null;
  const brainerInvolved = a.brainerFirst && [from, to].some((x) => isBrainer(a.members.find((m) => m.address === x)));
  return brainerInvolved ? null : "row";
}

// reorder.js's `space.move` is `{ id, index }`, index 1-based in the list it was given: `ids` with `id` taken out and put at that slot.
export function moveTo(ids, id, index) {
  const rest = ids.filter((x) => x !== id);
  rest.splice(Math.max(0, Math.min(index - 1, rest.length)), 0, id);
  return rest;
}

// What a release did, from the one action reorder.js's `release` returned: `{ order }` (the new flat order of the rows, to keep), `{ move }` (the
// `space.move` args to run: the Spaces list's own action) or null (a click is the pressed thing's own on_click; an illegal drop is nothing).
export function settle(view, action) {
  if (action?.run !== "space.move") return null;
  const { id: from, index } = action.args;
  const to = itemIds(view.groups)[index - 1]; // the reducer's index counts headers and rows; a row move wants its slot among the rows only
  const kind = dropKind(view, from, to);
  if (kind === "row") {
    const ids = rowIds(view.groups);
    return { order: moveTo(ids, from, ids.indexOf(to) + 1) };
  }
  if (kind !== "group") return null;
  const target = targetOf(view.groups, to);
  return { move: { id: headerOf(view.groups, from).space, index: view.spaces.findIndex((s) => s.id === target.space) + 1 } };
}

// What the gesture draws: what dims (the dragged row; a dragged header dims its whole group, header and rows) and the insertion line
// `{ id, edge }` (on the target row for a reorder; for a move, on the edge of the target group, as a whole, the dragged group lands beside:
// above its header going up, below its last row going down, or below its header when it is folded and has no rows drawn).
const NOTHING = Object.freeze({ dim: new Set(), line: null });
export function look(view, { pressed, over }) {
  if (!view || pressed === null) return NOTHING;
  const kind = over === null ? null : dropKind(view, pressed, over);
  const source = headerOf(view.groups, pressed);
  const dim = new Set(over === pressed ? [] : source ? [source.id, ...source.members.map((m) => m.address)] : [pressed]);
  if (kind === "row") {
    const ids = rowIds(view.groups);
    const down = ids.indexOf(pressed) < ids.indexOf(over);
    return { dim, line: { id: down ? view.tails?.get(over) ?? over : over, edge: down ? "bottom" : "top" } };
  }
  if (kind !== "group") return { dim, line: null };
  const target = targetOf(view.groups, over);
  if (view.groups.indexOf(source) > view.groups.indexOf(target)) return { dim, line: { id: target.id, edge: "top" } };
  // Below its last drawn element: the header when folded, else the last row, or that row's last unfolded sub-row (`tails`: row address -> sub-row id).
  const last = target.members.at(-1).address;
  return { dim, line: { id: view.folded?.has(target.id) ? target.id : view.tails?.get(last) ?? last, edge: "bottom" } };
}
