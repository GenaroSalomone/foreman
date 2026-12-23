// Saved views (Linear's model): a view is its FILTER (which issues) plus its DISPLAY (how they are drawn),
// kept apart, with a name. Pure: no app import (views.test.mjs). The store is one JSON file under the app's
// home; this file only parses, validates and changes it. Behavior: README.md, "Views".

export const VERSION = 1;
export const SCOPE_IDS = ["all", "author", "assigned", "mentioned"];
export const STATE_IDS = ["open", "closed", "any"];
export const WORK_IDS = ["any", "none", "active"];
export const GROUP_IDS = ["repo", "none"];
export const ORDER_IDS = ["updated", "number"];
export const MAX_VIEWS = 24;
export const MAX_NAME = 40;

// FILTER: which issues. `repo` "all" or one `owner/repo`; `text` the title/repo/number search.
export const FILTER = { group: "work", scope: "all", state: "open", repo: "all", work: "any", text: "" };
// DISPLAY: how they are drawn. `grouping` "repo" (a header per repo under All repos) or "none"; `order` by update or number.
export const DISPLAY = { grouping: "repo", order: "updated" };

const pick = (value, ids, fallback) => (ids.includes(value) ? value : fallback);

export function filterOf(f) {
  const x = f && typeof f === "object" ? f : {};
  return {
    group: pick(x.group, ["work", "personal"], FILTER.group), scope: pick(x.scope, SCOPE_IDS, FILTER.scope),
    state: pick(x.state, STATE_IDS, FILTER.state), repo: typeof x.repo === "string" && x.repo ? x.repo : FILTER.repo,
    work: pick(x.work, WORK_IDS, FILTER.work), text: typeof x.text === "string" ? x.text.slice(0, 200) : "",
  };
}
export function displayOf(d) {
  const x = d && typeof d === "object" ? d : {};
  return { grouping: pick(x.grouping, GROUP_IDS, DISPLAY.grouping), order: pick(x.order, ORDER_IDS, DISPLAY.order) };
}

export const cleanName = (name) => String(name ?? "").replace(/[\x00-\x1f\x7f-\x9f]/g, " ").replace(/\s+/g, " ").trim().slice(0, MAX_NAME);

// What a first run offers: the question this panel exists to answer, and its mirror.
export const SEED = [
  { name: "Ready to dispatch", filter: { ...FILTER, work: "none" }, display: { ...DISPLAY } },
  { name: "In flight", filter: { ...FILTER, work: "active" }, display: { ...DISPLAY } },
];

// A store from its file text. Absent file: the seed. A file that is not ours or is unreadable: `bad`, the
// seed shown, and nothing writable until a person saves (saving replaces it knowingly).
export function parseStore(text) {
  if (text === null || text === undefined) return { views: SEED.map(clone), handed: {}, bad: false };
  try {
    const s = JSON.parse(text);
    if (!s || s.version !== VERSION || !Array.isArray(s.views)) throw new Error("not a views file");
    const views = [];
    for (const v of s.views) {
      const name = cleanName(v?.name);
      if (name && !views.some((w) => w.name === name)) views.push({ name, filter: filterOf(v.filter), display: displayOf(v.display) });
    }
    const handed = {};
    for (const [k, at] of Object.entries(s.handed && typeof s.handed === "object" ? s.handed : {})) if (typeof at === "number" && Number.isFinite(at) && at > 0 && at < 8.64e15) handed[k] = at;
    return { views: views.slice(0, MAX_VIEWS), handed, bad: false };
  } catch {
    return { views: SEED.map(clone), handed: {}, bad: true };
  }
}
const clone = (v) => ({ name: v.name, filter: { ...v.filter }, display: { ...v.display } });
export const serialize = (store) => `${JSON.stringify({ version: VERSION, views: store.views, handed: store.handed }, null, 2)}\n`;

// Save under a name: the same name replaces that view in place, a new one goes last. Refuses an empty name
// and a full store (returns the store unchanged and the reason).
export function save(store, name, filter, display) {
  const n = cleanName(name);
  if (!n) return { store, error: "Name the view first." };
  const view = { name: n, filter: filterOf(filter), display: displayOf(display) };
  const i = store.views.findIndex((v) => v.name === n);
  if (i < 0 && store.views.length >= MAX_VIEWS) return { store, error: `At most ${MAX_VIEWS} views.` };
  const views = i < 0 ? [...store.views, view] : store.views.map((v, j) => (j === i ? view : v));
  return { store: { ...store, views, bad: false }, error: null };
}
export const remove = (store, name) => ({ ...store, views: store.views.filter((v) => v.name !== name) });
export const markHanded = (store, key, at) => ({ ...store, handed: { ...store.handed, [key]: at } });

// The view a screen is showing, if it still equals one saved: the pill that stays lit.
export const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);
export function activeView(store, filter, display) {
  const f = filterOf(filter);
  const d = displayOf(display);
  return store.views.find((v) => same(v.filter, f) && same(v.display, d))?.name ?? null;
}

// DISPLAY applied: the order of rows (gh already sorts by update, newest first, so "updated" keeps it).
export function ordered(rows, order) {
  return order === "number" ? [...rows].sort((a, b) => b.number - a.number) : rows;
}
