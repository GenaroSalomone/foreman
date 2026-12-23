// Agents in grouped or priority views; parents take their most urgent sub-agent's place.
//
// foreman's clone of the app's own `agents` mod (the app replaces its shipped mods whole on every
// start, so the clone is ours to keep in step). The one change: a row's icon says the role, a brain for
// a brainer and a hard hat for an executor, read from the terminal's labels (role.js); every other
// terminal keeps the app's program icon. The other change: in "Grouped by space" the groups are drawn in the Spaces list's order. A space
// group's HEADER is the handle of the whole space: dragged onto another group it moves there with the Spaces list's own `space.move`
// (a click without movement still folds it). A row only reorders inside its own group (the order kept across restarts); it never leaves
// it. order.js (pure) decides what a drop means, the gesture is reorder.js, a byte copy of foreman-spaces' reducer (a mod cannot import
// outside its folder; test 1360 holds the copy). The last change: only the agents of the Spaces list's Personal / Work tab are listed,
// in every view (group.js inTab, from what foreman-spaces keeps in shared state). And in "Grouped by space" a row is two lines (name; model
// and age), and a space's brainer IS its header: its row carries the space's name, drags the space and folds it (the chevron shown while
// the pointer is on it), and its executors hang under it on an indent guide. A space with no brainer, or a folded one, keeps the header.

import { View, div, image, svg } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { roleIcon, roleOf } from "./role.js";
import { foldedFrom, foldedText, inTab, leadOf } from "./group.js";
import { arrange, barOf, drawnSubs, dropKind, lanes, look, orderFrom, orderText, settle, tailsOf } from "./order.js";
import { IDLE, enter, leave, press, release } from "./reorder.js";
import { modelLabel } from "./label.js";
import { brainerModel, ClaudeSessions, modelFor } from "./model.js";
import { agents, terminals, panes, focused, spaces, run, theme, shared, setShared, setAgentOrder, openOverlay, closeOverlay, props, window, layout, hc, readTextFile, watchFolder } from "herdr";

function find(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const found = find(child, id);
    if (found) return found;
  }
  return null;
}

// The sidebar's rail goes by its width, not a flag: dragging its edge narrows it too.
const narrow = () => (find(layout(), "sidebar")?.size?.px ?? Infinity) < 160;

// To the rail (on macOS wide enough for the traffic lights), or back to the width it had.
function toggleSidebar() {
  const width = find(layout(), "sidebar")?.size?.px;
  if (!narrow()) setShared("sidebar.width", width);
  // Mods edited before the rail went by width still read the flag.
  setShared("sidebar.collapsed", !narrow());
  run("layout.resize", { id: "sidebar", px: narrow() ? (shared("sidebar.width") ?? 268) : window()?.platform === "macos" ? 76 : 44 });
}

const clean = (s) => (s ?? "").replace(/^[^\p{L}\p{N}]+/u, "").trim();

function leadPanes(all) {
  const leads = new Map();
  for (const p of all) {
    if (!p.terminal) continue;
    const current = leads.get(p.tab);
    // First agent, else first focused terminal, else first terminal in the tab.
    if (!current || (!current.program?.agent && (p.program?.agent || (!current.focused && p.focused)))) leads.set(p.tab, p);
  }
  return leads;
}

function title(tab, l) {
  const prog = l?.program?.name;
  const live = clean(l?.title);
  // clean() would strip a path's leading ~ or /: test the title with only its status glyph gone.
  const path = /^[~/]|^[A-Za-z]:\\/.test((l?.title ?? "").replace(/^[^\p{L}\p{N}~/]+/u, ""));
  const telling = live && live !== prog && !path && !live.includes("@") && live.toLowerCase() !== l?.program?.key;
  return (tab.name === prog || !tab.named) && telling ? live : tab.name;
}
const RANK = { blocked: 4, done: 3, working: 2, idle: 1 };
// A sub-agent without a pane isn't in agents(): its raw word, error counting as
// blocked. It's never done: it reports to its parent, and the parent's done is the news.
const kidStatus = (k, listed) => {
  const s = listed.get(k.address) ?? k.status;
  return s === "error" ? "blocked" : s === "done" ? "idle" : s;
};
const SORTS = [
  { id: "priority", label: "Priority", icon: "clock" },
  { id: "grouped", label: "Grouped by space", icon: "layers" },
];
const sortOf = () => SORTS.find((s) => s.id === shared("agents.sort")) ?? SORTS[0];
const SECTION = { 4: "Needs you", 3: "Done", 2: "Working", 1: "Idle" };
const SECTION_STATUS = { 4: "blocked", 3: "done", 2: "working" };

function duration(ms) {
  const m = Math.floor(ms / 60000);
  if (m < 1) return "<1m";
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  return h < 24 ? `${h}h` : `${Math.floor(h / 24)}d`;
}

// The agent's icon from the app's program table: a one-color glyph or a picture.
function icon(p, size, color) {
  if (!p?.icon) return null;
  return p.tint ? svg(p.icon).size(size).flex_none().text_color(color) : image(p.icon).w(size).h(size).flex_none();
}

export default class Agents extends View {
  init(_props, cx) {
    if (props()?.sortMenu) return;
    // Folded groups survive a restart; a folded agent's sub-agents (an address) do not.
    this.folded = foldedFrom(localStorage.getItem("folded"));
    // Each agent's last state and when it changed (ms), kept across restarts.
    this.changed = JSON.parse(localStorage.getItem("changed") ?? "{}");
    this.pendingPins = JSON.parse(localStorage.getItem("pins") ?? "[]");
    if (!this.pendingPins.length) localStorage.removeItem("pins");
    this.migratingPins = new Set();
    this.claudeSessions = new ClaudeSessions({ hc, readTextFile, watchFolder });
    // The order the user dragged the agents into, and the drag in progress (reorder.js's state, read by row() to draw it).
    this.order = orderFrom(localStorage.getItem("order"));
    this.gesture = IDLE; // pressed/over are a row's address or a space group header's id
    this.view = null; // what render() drew, for the drag to read: null where nothing drags (priority, the rail)
    cx.timer.every(30000, (cx) => {
      this.claudeSessions.refresh(cx);
      cx.notify();
    });
  }

  // Stamps agents whose state changed. Done and idle count as one: looking at a
  // finished agent turns done into idle, and looking isn't the agent doing anything.
  track(list, now) {
    let dirty = false;
    for (const a of list) {
      const s = a.status === "done" ? "idle" : a.status;
      if (this.changed[a.address]?.s === s) continue;
      this.changed[a.address] = { s, at: now };
      dirty = true;
    }
    if (!dirty) return;
    // Gone and old: the list alone is empty right after a start.
    const listed = new Set(list.map((a) => a.address));
    for (const [k, c] of Object.entries(this.changed)) if (!listed.has(k) && now - c.at > 30 * 86400000) delete this.changed[k];
    localStorage.setItem("changed", JSON.stringify(this.changed));
  }

  // Keep offline pins until their terminal returns, and keep each pending until
  // core echoes the label so a failed write doesn't erase the old pin.
  migratePins(all) {
    const listed = new Map(all.filter((x) => x.state === "live").map((x) => [x.address, x]));
    const pending = this.pendingPins.filter((address) => {
      const terminal = listed.get(address);
      if (!terminal) return true;
      if (terminal.labels?.["herdr.pinned"]) return false;
      if (!this.migratingPins.has(address)) {
        this.migratingPins.add(address);
        run("terminal.pin", { terminal: address, pinned: true });
      }
      return true;
    });
    if (pending.length === this.pendingPins.length) return;
    this.pendingPins = pending;
    if (pending.length) localStorage.setItem("pins", JSON.stringify(pending));
    else localStorage.removeItem("pins");
  }

  // Group headers fold and unfold here, and the set is kept.
  toggleGroup(id) {
    this.folded.has(id) ? this.folded.delete(id) : this.folded.add(id);
    localStorage.setItem("folded", foldedText(new Set([...this.folded].filter((x) => /^(sp-|sec-|pinned)/.test(x)))));
  }

  // The drag's state (reorder.js) and what a change of it does: draw, and keep the order a release ends in.
  drag(next, cx) {
    if (next === this.gesture) return; // the reducer returns the SAME object when nothing changed
    this.gesture = next;
    cx?.notify();
  }
  // The pointer is over `id` (a row or a header): a target only where dropKind accepts it. Read the gesture when the event comes: a press does not repaint.
  overHere(id, cx) {
    const g = this.gesture;
    this.drag(enter(g, id, dropKind(this.view, g.pressed, id) !== null), cx);
  }
  // The pointer wiring of what can be dragged (a row, a space header): press starts, moving over reports the target, release ends.
  dragOn(el, id) {
    return el
      .on_mouse_down("left", () => this.drag(press(this.gesture, id)))
      .on_mouse_move((_e, cx) => this.overHere(id, cx))
      .on_mouse_up("left", (_e, cx) => this.finish(id, cx));
  }
  finish(id, cx) {
    if (!this.view) return; // priority and the rail draw no drag: the list's own mouse-up reaches here all the same
    const { state, action } = release(this.gesture, id, lanes(this.view.groups));
    this.drag(state, cx);
    const done = settle(this.view, action);
    if (!done) return;
    if (done.move) run("space.move", done.move);
    else {
      this.order = [...done.order, ...this.order.filter((a) => this.hidden.has(a))];
      localStorage.setItem("order", orderText(this.order));
    }
    cx?.notify();
  }

  since(a) {
    return this.changed[a.address]?.at ?? 0;
  }

  rank(a) {
    return RANK[a.status] ?? 0;
  }

  sortMenu(t) {
    const on = sortOf().id;
    return v_flex()
      .w_full()
      .p(5)
      .bg(t.popover)
      .text_size(12.8)
      .child(div().px(8).pt(4).pb(6).text_size(11).text_color(t.dim).child("Sort agents"))
      .children(SORTS.map((s) => h_flex()
        .id(`sort-${s.id}`)
        .h(31)
        .px(8)
        .gap(9)
        .rounded(7)
        .items_center()
        .text_color(t.foreground)
        .hover((el) => el.bg(t.hover))
        .on_click(() => {
          setShared("agents.sort", s.id);
          closeOverlay(props().overlay);
        })
        .child(svg(`mods/workspace-chrome/${s.icon}.svg`).size(14).flex_none().text_color(t.muted))
        .child(div().flex_1().child(s.label))
        .when(s.id === on, (el) => el.child(svg("mods/workspace-chrome/check.svg").size(14).flex_none().text_color(t.foreground)))));
  }

  // Live sub-agents of `addr`, depth first, each with the tree lines in front of it.
  // `to` is the terminal a row's click focuses: its own, else (no pane to show) its owner's.
  tree(all, addr, lead = [], owner = addr) {
    const kids = all.filter((k) => k.parent === addr && k.state === "live" && !this.hidden.has(k.address));
    return kids.flatMap((k, i) => {
      const last = i === kids.length - 1;
      const to = this.listed.has(k.address) ? k.address : owner;
      return [
        { t: k, to, lines: [...lead, last ? "└" : "├"] },
        ...this.tree(all, k.address, [...lead, last ? "" : "│"], to),
      ];
    });
  }

  subRow(t, s, shown, compact, bar, guide = null) {
    const k = s.t;
    const st = kidStatus(k, this.listed);
    const pic = icon(k.program, 14, t.foreground);
    const on = k.address === shown;
    return h_flex()
      .id(`sub-${k.address}`)
      .relative()
      .pl(39)
      .pr(8)
      .rounded(8)
      .h(26)
      .flex_none()
      .gap(0)
      .items_center()
      .text_size(12.5)
      .when(on, (el) => el.bg(t.raised))
      .when(guide !== null, (el) => el.child(guide))
      .when(Boolean(bar), (el) => el.child(bar))
      .hover((s) => s.bg(t.hover))
      .on_click(() => run("pane.focus", { terminal: s.to }))
      .children(s.lines.map(l => div().self_start().mt(-4).w(9).h(17).mr(4).flex_none()
        .when(Boolean(l), el => el.border_l(1.5).border_color(t.input))
        .when(l === "└" || l === "├", el => el.border_b(1.5).rounded_bl(6))))
      .when(Boolean(pic), el => el.child(div().mr(8).child(pic)))
      .child(div().flex_1().truncate().text_color(on ? t.foreground : t.muted).child(k.name || k.template || k.program?.name || k.address))
      .child(this.status(t, { status: st }, compact));
  }

  // compact: a ! for blocked where a header already says "Needs you".
  status(t, a, compact = false) {
    const color = t[a.status] ?? t.dim;
    if (a.status === "working") return svg("mods/workspace-chrome/spinner.svg").size(12).mx(1).flex_none().text_color(t.working).spin(900);
    if (a.status === "blocked" && compact) return div().size(14).flex_none().rounded(4).bg(t.blocked + "26").text_size(10.5).font_bold().text_color(t.blocked).flex().items_center().justify_center().child("!");
    if (a.status === "blocked") return div().flex_none().px(6).h(18).rounded(5).bg(t.blocked + "26").text_size(10.5).font_semibold().text_color(t.blocked).flex().items_center().child("Needs you");
    // Idle: a ring; done: a dot.
    if (a.status === "idle") return div().size(7).mx(3).flex_none().rounded(4).border(1.5).border_color(t.idle ?? t.dim);
    return div().size(7).mx(3).flex_none().rounded(4).bg(a.status === "done" ? color : t.dim + "00");
  }

  render(cx) {
    const t = theme();
    if (props()?.sortMenu) return this.sortMenu(t);
    const collapsed = narrow();
    const sort = sortOf();
    const every = agents();
    this.listed = new Map(every.map((a) => [a.address, a.status]));
    const all = terminals();
    const byAddress = new Map(all.map((x) => [x.address, x]));
    const claude = new Map();
    for (const a of every) {
      const terminal = byAddress.get(a.address);
      if (a.app === "claude-code" && terminal?.state === "live" && roleOf(terminal) === "brainer") claude.set(a.address, terminal);
    }
    this.claudeSessions.sync(claude, cx);
    const publishedModels = shared("foreman.cockpit.models");
    this.migratePins(all);
    const shown = focused()?.agent;
    const now = Date.now();
    this.track(every, now);
    // Read once, here: the tab filter and the rows below both need each agent's space.
    const spaceList = spaces();
    const tabs = new Map(), spaceOfTab = new Map();
    for (const s of spaceList) for (const tab of s.tabs) tabs.set(tab.id, tab), spaceOfTab.set(tab.id, s.id);
    const spaceOf = (a) => spaceOfTab.get(a.tab) ?? a.space;
    // Only the chosen tab's agents from here on, a sub-agent's own row included (the status maps above keep them all).
    let list = inTab(every, shared("foreman.spaces.orgs"), shared("foreman.spaces.tab"), spaceOf);
    this.hidden = new Set(every.map((a) => a.address));
    for (const a of list) this.hidden.delete(a.address);
    // A kept sub-agent (one with a pane) is in agents() too: where a tree shows
    // it, it gets no row of its own, unless it's pinned.
    const subsOf = new Map(list.map((a) => [a.address, collapsed ? [] : this.tree(all, a.address)]));
    const nested = new Set([...subsOf.values()].flatMap((subs) => subs.map((s) => s.t.address)));
    list = list.filter((a) => a.pinned || !nested.has(a.address));
    const tabCounts = new Map();
    for (const a of list) tabCounts.set(a.tab, (tabCounts.get(a.tab) ?? 0) + 1);
    const byPriority = sort.id === "priority";
    const urgency = new Map(list.map((a) => [a.address, Math.max(this.rank(a), ...subsOf.get(a.address).map((s) => RANK[kidStatus(s.t, this.listed)] ?? 0))]));
    const rankOf = (a) => urgency.get(a.address);
    if (byPriority) list = [...list].sort((x, y) => rankOf(y) - rankOf(x) || this.since(y) - this.since(x) || y.seq - x.seq);
    const pinned = list.filter((a) => a.pinned);
    const rest = list.filter((a) => !a.pinned);
    list = [...pinned, ...rest];
    setAgentOrder(list.map((a) => a.address));

    // The indent guide of the rows under a space's name, one line down the group.
    const guide = () => div().absolute().left(16).top(0).bottom(0).w(1).bg(t.dim).opacity(0.4);
    const withKids = (a, i, g) => {
      const subs = subsOf.get(a.address);
      const bar = (s) => { const line = barOf(feel.line, a, s); return line ? insertion(line) : null; };
      const hangs = g?.brainerFirst === true; // a space group; Pinned, the rail and the priority sections draw `row`
      return [hangs ? spaceRow(a, g, subs) : row(a, i, subs), ...drawnSubs(subs, this.folded.has(a.address)).map((s) => this.subRow(t, s, shown, byPriority, bar(s), hangs ? guide() : null))];
    };

    // The fold chevron; folded, the count too, colored by the most urgent one.
    const fold = (a, subs) => {
      const sts = subs.map((s) => kidStatus(s.t, this.listed));
      const top = sts.reduce((m, s) => ((RANK[s] ?? 0) > (RANK[m] ?? 0) ? s : m), null);
      const open = !this.folded.has(a.address);
      return div()
        .id(`fold-${a.address}`)
        .h(18)
        .px(3)
        .gap(3)
        .flex()
        .items_center()
        .rounded(4)
        .text_size(11)
        .text_color(open ? t.dim : (t[top] ?? t.dim))
        .cursor_pointer()
        .hover((s) => s.bg(t.hover).text_color(t.foreground))
        .on_click((_e, cx) => {
          cx.stop_propagation();
          open ? this.folded.add(a.address) : this.folded.delete(a.address);
          cx.notify();
        })
        .child(svg(`mods/workspace-chrome/chevron-${open ? "down" : "right"}.svg`).size(11).flex_none())
        .when(!open, (el) => el.child(String(subs.length)));
    };

    // A row reads "space \u00b7 detail": the detail is a tab someone named or the
    // agent's own title, never an automatic tab number unless two rows would
    // otherwise read the same.
    // Read the pane snapshot once: every host read copies the whole list into JS.
    const leads = leadPanes(panes());
    const labels = new Map(list.map(a => {
      const tab = tabs.get(a.tab);
      const many = tabCounts.get(a.tab) > 1;
      return [a.address, tab ? title(many ? { ...tab, named: false } : tab, many ? a : leads.get(a.tab)) : (a.title || a.program?.name || "")];
    }));
    const label = (a) => labels.get(a.address);
    const detail = new Map(list.map(a => [a.address, /^\d+$/.test(label(a)) ? null : label(a)]));
    const seen = {};
    for (const a of list) { const k = `${a.space_name}\u0000${detail.get(a.address) ?? ""}`; seen[k] = (seen[k] ?? 0) + 1; }
    for (const a of list) {
      if (detail.get(a.address) == null && seen[`${a.space_name}\u0000`] > 1) detail.set(a.address, label(a));
    }

    // The insertion line on the edge of the row or header it is drawn in.
    const insertion = (line) => div().absolute().left(0).right(0).h(2).bg(t.accent).when(line.edge === "bottom", (bar) => bar.bottom(0), (bar) => bar.top(0));

    // What every form of a row says of its agent.
    const factsOf = (a) => {
      const terminal = byAddress.get(a.address);
      const role = roleIcon(terminal);
      const kind = roleOf(terminal);
      return {
        kind,
        pic: role ? svg(role).size(16).flex_none().text_color(t.foreground) : icon(a.program, 16, t.foreground),
        model: kind === "brainer" ? brainerModel(a, terminal, this.claudeSessions.verified(a.address)) :
          kind === "executor" ? modelFor(publishedModels, terminal, now) : null,
        machine: a.address.includes("/") ? a.address.split("/")[0] : null, // an agent on another machine (`vps/t7`) says which
      };
    };
    // A row's own small button (the pin, a space's fold), shown while the pointer is on the row.
    const rowButton = (id, tip, icon, act) => div()
      .id(id)
      .flex_none()
      .p(2)
      .rounded(4)
      .text_color(t.dim)
      .cursor_pointer()
      .hover((s) => s.bg(t.hover).text_color(t.foreground))
      .tooltip(tip)
      .on_click((_e, cx) => {
        cx.stop_propagation();
        act();
        // The row moves away from under the pointer, and no hover-out comes.
        this.hovered = null;
        cx.notify();
      })
      .child(svg(`mods/workspace-chrome/${icon}.svg`).size(13));
    const pinOf = (a) => rowButton(`pin-${a.address}`, a.pinned ? "Unpin" : "Pin to the top", a.pinned ? "pin-off" : "pin",
      () => run("terminal.pin", { terminal: a.address, pinned: !a.pinned }));
    // The icon folds the row's sub-agents, when it has any.
    const iconOf = (a, pic, subs) => div().id(`agent-fold-${a.address}`)
      .when(subs.length > 0, el => el.on_click((_e, cx) => {
        cx.stop_propagation();
        this.folded.has(a.address) ? this.folded.delete(a.address) : this.folded.add(a.address);
        cx.notify();
      })).child(pic);
    // The pointer on a row: what shows only then, and the drag's target. `id` is what a drag over it means.
    const hoverOn = (el, a, id) => el.on_hover((on, cx) => {
      if (on) {
        this.hovered = a.address;
        if (this.view !== null) this.overHere(id, cx);
      } else if (this.hovered === a.address) this.hovered = null;
      cx.notify();
    });

    // Grouped by space: a row under its space's name, or, for the space's brainer, the row that IS the space (`lead`): its name, the
    // handle that drags the whole space, and the chevron that folds it.
    const spaceRow = (a, g, subs) => {
      const brainer = leadOf(g, isBrainer);
      const lead = a === brainer;
      const { kind, pic, model, machine } = factsOf(a);
      const when = this.since(a);
      const { dim, line } = feel;
      const hovered = this.hovered === a.address;
      const said = [modelLabel(model), when ? duration(now - when) : null, machine].filter(Boolean).join(" · ");
      const named = detail.get(a.address) ?? (/^\d+$/.test(label(a)) ? a.program?.name || label(a) : label(a));
      const mine = line !== null && (line.id === a.address || (lead && line.id === g.id));
      const quiet = a.status === "idle" && !a.focused;
      // Under a brainer an executor goes without its icon, the guide says it; any other program, and a row of a space with no brainer, keeps it.
      const shows = Boolean(pic) && (lead || kind !== "executor" || brainer === null);
      const el = h_flex()
        .id(`ag-${a.address}`)
        .relative()
        .pl(lead ? 8 : 34)
        .pr(8)
        .py(5)
        .when(lead, (el) => el.mt(6))
        .flex_none()
        .rounded(8)
        .items_center()
        .gap(8)
        .when(a.focused, (el) => el.bg(t.selected))
        .cursor_pointer()
        .hover((s) => s.bg(t.hover))
        .when(dim.has(a.address), (el) => el.opacity(0.5))
        .when(!lead, (el) => el.child(guide()))
        .when(mine, (el) => el.child(insertion(line)))
        .when(shows, (el) => el.child(iconOf(a, pic, subs)))
        .child(v_flex().flex_1().min_w(0)
          .child(div().w_full().min_w(0).truncate().text_color(quiet ? t.muted : t.foreground).when(lead, (el) => el.font_semibold()).child(lead ? g.label : named))
          .when(said !== "", (el) => el.child(div().w_full().min_w(0).truncate().text_size(11.5).text_color(t.dim)
            .when(Boolean(model), (el) => el.tooltip(model)).child(said))))
        .when(subs.length > 0, (el) => el.child(fold(a, subs)))
        .when(hovered, (el) => el.child(pinOf(a)))
        .when(hovered && lead, (el) => el.child(rowButton(`group-fold-${g.id}`, "Fold", "chevron-down", () => this.toggleGroup(g.id))))
        .child(this.status(t, a))
        .on_click(() => run("pane.focus", { pane: a.pane }));
      const handle = lead ? g.id : a.address;
      return hoverOn(this.dragOn(el, handle), a, handle);
    };

    const row = (a, i, subs = []) => {
      const { pic, model, machine } = factsOf(a);
      const more = detail.get(a.address);
      if (collapsed) {
        return h_flex()
          .id(`ag-${a.address}`)
          .when(Boolean(model), (el) => el.tooltip(model))
          .h(26)
          .px(8)
          .flex_none()
          .items_center()
          .gap(4)
          .hover((s) => s.bg(t.hover))
          .on_click(() => run("pane.focus", { pane: a.pane }))
          .child(div().flex_1().min_w(0).whitespace_nowrap().text_right().text_color(t.muted).child(String(i + 1)))
          .child(h_flex().w(14).flex_none().items_center().justify_center().child(this.status(t, a, true)));
      }
      const when = this.since(a);
      const idle = a.status === "idle" && !a.focused;
      const isPinned = a.pinned;
      // No space above it (priority, pinned): the row names its space.
      return hoverOn(h_flex()
        .id(`ag-${a.address}`)
        .relative()
        .px(8)
        .h(30)
        .flex_none()
        .rounded(8)
        .items_center()
        .gap(9)
        .when(a.focused, (el) => el.bg(t.selected))
        .cursor_pointer()
        .hover((s) => s.bg(t.hover))
        .when(feel.dim.has(a.address), (el) => el.opacity(0.5))
        .when(feel.line?.id === a.address, (el) => el.child(insertion(feel.line)))
        // The drag is only in "Grouped by space" (no view elsewhere); the list's own handlers end or cancel it.
        .when(this.view !== null, (el) => this.dragOn(el, a.address))
        .on_click(() => run("pane.focus", { pane: a.pane }))
        .when(Boolean(pic), el => el.child(iconOf(a, pic, subs)))
        .child(h_flex().flex_1().min_w(0).gap(5).items_center()
          .child(div().min_w(0).max_w(more ? 120 : 200).truncate().text_color(idle ? t.muted : t.foreground).child(a.space_name || label(a)))
          .when(Boolean(more), el => el.child(div().flex_1().min_w(0).truncate().text_color(t.dim).child(`\u00b7 ${more}`))))
        .when(Boolean(model), el => el.child(div().flex_shrink_1().min_w(0).max_w(88).truncate().text_right()
          .text_size(10).text_color(t.dim).tooltip(model).child(modelLabel(model))))
        .when(Boolean(machine), el => el.child(div().text_size(10).text_color(t.dim).child(machine)))
        .when(subs.length > 0, el => el.child(fold(a, subs)))
        .when(this.hovered === a.address, el => el.child(pinOf(a)))
        .when(this.hovered !== a.address && Boolean(when), el => el.child(div().flex_none().text_size(11).text_color(t.dim).child(duration(now - when))))
        .child(this.status(t, a, byPriority && !isPinned)), a, a.address);
    };

    // Groups: spaces (grouped) or priority sections, by id, so a space's agents are one group wherever agents() puts them.
    let groups = pinned.length ? [{ id: "pinned", space: null, label: "Pinned", status: null, brainerFirst: false, members: pinned }] : [];
    // A space group IS a space: `space` is the id the Spaces list knows it by (the tab's space, else the agent's own).
    for (const a of rest) {
      const r = rankOf(a) || RANK.idle;
      const id = byPriority ? `sec-${r}` : `sp-${a.space}`;
      const at = groups.find((g) => g.id === id);
      if (at) at.members.push(a);
      else groups.push({ id, space: byPriority ? null : (spaceOfTab.get(a.tab) ?? a.space), label: byPriority ? SECTION[r] : a.space_name || "", status: byPriority ? SECTION_STATUS[r] : null, brainerFirst: !byPriority, members: [a] });
    }

    // Grouped by space: the groups in the Spaces list's order, each with the brainer first and its executors after in the order the user
    // dragged them into. The keyboard order follows what is drawn. Priority keeps its own order (urgency): no drag there, so no view.
    const isBrainer = (a) => roleOf(byAddress.get(a.address)) === "brainer";
    if (!byPriority) {
      groups = arrange(groups, spaceList.map((s) => s.id), this.order, isBrainer);
      setAgentOrder(groups.flatMap((g) => g.members).map((a) => a.address));
    }
    // The insertion line below a group goes under its last sub-row too: a row with unfolded sub-rows names the last of them.
    const tails = byPriority || collapsed ? new Map() : tailsOf(rest, subsOf, this.folded);
    this.view = byPriority || collapsed ? null : { groups, spaces: spaceList, isBrainer, folded: this.folded, tails };
    // What the gesture draws, once per render: every row reads it.
    const feel = look(this.view, this.gesture);

    // A group's header; it folds the group. Folded, it says how many and the most urgent state, on a space's row with its chevron first.
    const header = (g) => {
      const open = !this.folded.has(g.id);
      const top = g.members.reduce((m, a) => ((RANK[a.status] ?? 0) > (RANK[m] ?? 0) ? a.status : m), null);
      // The header of a space is its drag handle (Pinned and the priority sections have none); a click without movement still folds.
      const draggable = this.view !== null && g.space != null;
      const { dim, line } = feel;
      const chevron = (el) => el.child(svg("mods/workspace-chrome/chevron-right.svg").size(11).flex_none().text_color(t.dim));
      const asRow = draggable && !open; // a folded space: one row, not a caption
      return h_flex()
        .id(g.id)
        .relative()
        .px(8)
        .when(!asRow, (el) => el.pt(8).h(30).gap(6).text_size(11).font_medium())
        .when(asRow, (el) => el.mt(6).h(30).gap(8).rounded(8).font_semibold())
        .flex_none()
        .items_center()
        .cursor_pointer()
        .hover((s) => s.text_color(t.foreground))
        .when(dim.has(g.id), (el) => el.opacity(0.5))
        .when(line?.id === g.id, (el) => el.child(insertion(line)))
        .when(draggable, (el) => this.dragOn(el, g.id)
          .on_hover((on, cx) => { if (on) this.overHere(g.id, cx); }))
        .on_click((_e, cx) => {
          this.toggleGroup(g.id);
          cx.notify();
        })
        .when(asRow, (el) => el.child(chevron(div().w(16).flex_none().flex().justify_center())))
        .child(div().min_w(0).truncate().text_color(asRow ? t.muted : t[g.status] ?? t.dim).child(g.label))
        .when(asRow, (el) => el.child(div().flex_1()))
        .when(byPriority || !open, (el) => el.child(div().text_color(t.dim).font_weight(400).child(String(g.members.length))))
        .when(!asRow, (el) => el.child(div().flex_1()))
        .when(!open, (el) => el
          .when(!byPriority && top && top !== "idle", (el) => el.child(this.status(t, { status: top }, true)))
          .when(!asRow, chevron));
    };
    const rows = collapsed
      ? list.flatMap((a, i) => withKids(a, i))
      : groups.flatMap((g) => {
        const shut = this.folded.has(g.id);
        return [...(shut || leadOf(g, isBrainer) === null ? [header(g)] : []), ...(shut ? [] : g.members.flatMap((a, i) => withKids(a, i, g)))];
      });

    return v_flex()
      .size_full()
      .min_h(0)
      .bg(t.chrome)
      .border_t(1)
      .border_color(t.border)
      .text_size(13)
      .when(!collapsed, (el) =>
        el.child(
          h_flex()
            .px(16)
            .h(41)
            .pt(14)
            .pb(5)
            .flex_none()
            .items_center()
            .justify_between()
            .child(div().text_size(11.5).font_medium().text_color(t.dim).child("Agents"))
            .child(
              div()
                .id("ag-sort")
                .text_size(11)
                .text_color(t.dim)
                .hover((s) => s.text_color(t.foreground))
                .on_click(() => openOverlay({ mod: "foreman-agents", kind: "popup", width: 200, height: 140, props: { sortMenu: true } }))
                .tooltip(`Sort agents: ${sort.label}`)
                .child(svg(`mods/workspace-chrome/${sort.icon}.svg`).size(14)),
            ),
        ),
      )
      .when(this.listed.size === 0 && !collapsed, (el) =>
        el.child(div().px(12).text_size(12).text_color(t.dim).child("No agent status yet. Agents show up here when they report their status. Older versions and agents inside tmux may not.")),
      )
      .child(v_flex().id("ag-list").flex_1().min_h(0).px(collapsed ? 0 : 8).overflow_y_scrollbar().mode("always")
        .on_mouse_up("left", (_e, cx) => this.finish(null, cx))
        .on_hover((hovered, cx) => { if (!hovered) this.drag(leave(this.gesture), cx); })
        .children(rows))
      .when(collapsed, (el) =>
        el.child(
          h_flex()
            .h(28)
            .items_center()
            .justify_center()
            .child(
              div()
                .id("collapse")
                .text_size(13)
                .text_color(t.dim)
                .hover((s) => s.text_color(t.foreground))
                .on_click(toggleSidebar)
                .child("»"),
            ),
        ),
      );
  }
}
