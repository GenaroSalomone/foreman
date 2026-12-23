// GitHub issues for the person: the list and its filters on the left, the preview on the right.
// Behavior and install: README.md.

import { View, div } from "gpui-kit";
import { v_flex, h_flex, InputState, Input, TextView } from "gpui-base";
import { appHome, exec, hc, home, props, readTextFile, theme, writeTextFile } from "herdr";
import * as fs from "fs/promises";
import { GROUPS, groupOf, OWN, split } from "./groups.js";
import { brainerPane, brainerTerminal, deliveryArgs, deliveryArgsHc, listProblem, message, offer, outcome, SEND_TIMEOUT_MS, thrown } from "./handoff.js";
import { activeView, DISPLAY, FILTER, markHanded, ordered, parseStore, remove, save, serialize } from "./views.js";
import { chipsOf, executors, LANE_OF_REPO, linkWork, matchesWork, prOf, WORK } from "./work.js";
import { chip } from "./md.js";
import { markdown } from "./mdview.js";
import { ago, byRepo, headCount, headStatus, numWidth, repoLabels, showsState } from "./rows.js";
import { alarm, bar, button, colorOf, groupHead, kindOf, listRow, lookOf, RADIUS, ROW, SPACE, status, TEXT } from "./tokens.js";

const SCOPES = [
  { id: "all", label: "Involving", flag: "involves" },
  { id: "author", label: "Author", flag: "author" },
  { id: "assigned", label: "Assigned", flag: "assignee" },
  { id: "mentioned", label: "Mentioned", flag: "mentions" },
];
const STATES = [
  { id: "open", label: "Open" },
  { id: "closed", label: "Closed" },
  { id: "any", label: "Any" },
];
const FIELDS = "number,title,state,url,repository,updatedAt";
const DETAIL_FIELDS = "title,state,author,labels,body,comments,url";
const LIMIT = 200;
const COMMENTS = 50;
const PR_FIELDS = "number,url,state,headRefName,statusCheckRollup,closingIssuesReferences";
const PR_REPOS = 14; // repos asked for pull requests per refresh: the ones with the most issues
const GROUPINGS = [{ id: "repo", label: "By repo" }, { id: "none", label: "Flat" }];
const ORDERS = [{ id: "updated", label: "Updated" }, { id: "number", label: "Number" }];

// One line a person can act on, instead of gh's multi-line advice. The wording
// per case was measured from gh itself; anything unrecognised falls through.
function explain(text, code) {
  const s = String(text || "").toLowerCase();
  const wrap = (title, hint) => ({ title, hint });
  if (s.includes("program not found")) return wrap("gh is not installed", "Install it (`brew install gh`), then refresh.");
  if (s.includes("auth login") || s.includes("not logged in") || s.includes("authentication") || s.includes("not authenticated"))
    return wrap("gh is not signed in", "Run `gh auth login` in a terminal, then refresh.");
  if (s.includes("dial tcp") || s.includes("no such host") || s.includes("could not resolve") || s.includes("network is unreachable") ||
      s.includes("connection refused") || s.includes("connection reset") || s.includes("i/o timeout") || s.includes("tls handshake") || s.includes("proxyconnect") || s.includes("server misbehaving"))
    return wrap("GitHub is unreachable", "Check the network, then refresh.");
  const tail = String(text || "").trim().split("\n").filter(Boolean).slice(-2).join(" ");
  return wrap(code === null ? "gh could not run" : `gh failed (exit ${code})`, tail || "See the terminal for details.");
}

export default class Issues extends View {
  init(_props, cx) {
    this.scope = "all";
    this.state = "open";
    this.group = "work";
    this.repo = "all";
    this.filter = "";
    this.issues = [];
    this.busy = false;
    this.problem = null;
    this.loadedAt = null;
    this.listToken = 0;
    this.selected = null; // {number, title, url, repository} from the search
    this.detail = null;
    this.detailProblem = null;
    this.previewBusy = false;
    this.previewToken = 0;
    this.work = FILTER.work; // which issues by who works on them (saved with the filter)
    this.grouping = DISPLAY.grouping; // display, saved apart from the filter
    this.order = DISPLAY.order;
    this.store = parseStore(null); // saved views and the issues handed to a brainer
    this.storeText = null; // the file as read: writeTextFile only replaces what it still matches
    this.naming = false;
    this.saveNote = null;
    this.execs = [];
    this.execFresh = 0;
    this.execProblem = null;
    this.prs = [];
    this.prNote = null;
    this.links = new Map();
    this.prToken = 0;
    this.sent = {}; // `owner/repo#N` -> {busy|ok|fail, text}: a hand-off in this window
    this.input = InputState.new({ placeholder: "Filter by title, repo or number…" });
    this.input.on("change", (_e, cx) => {
      this.filter = this.input.value();
      cx.notify();
    });
    this.nameInput = InputState.new({ placeholder: "View name…" });
    const p = props() || {};
    if (typeof p.repo === "string" && p.repo.includes("/")) {
      this.repo = p.repo;
      this.group = groupOf({ repository: { nameWithOwner: p.repo } });
    }
    const linked = typeof p.issue === "string" ? /^(.+)#(\d+)$/.exec(p.issue) : null;
    if (linked) {
      this.preview({ number: Number(linked[2]), title: "", url: "",
        repository: { nameWithOwner: linked[1] } }, cx);
    }
    cx.spawn((cx) => this.configure(p.config, cx));
    this.loadStore(cx);
    this.readExecs(cx);
    cx.timer.every(5000, (cx) => this.readExecs(cx)); // hw's writers beat every 5 s
  }

  // This brain's own issue facts (groups.js, work.js), then the first list. No file: everything is Personal, no hand-off.
  async configure(given, cx) {
    if (typeof given === "string") {
      try {
        const c = JSON.parse(await readTextFile(given.startsWith("~/") ? `${home()}/${given.slice(2)}` : given));
        Object.assign(OWN, { workOrg: c.workOrg ?? null, excluded: c.excluded ?? [] });
        Object.assign(LANE_OF_REPO, c.lanes ?? {});
        if (this.repo) this.group = groupOf({ repository: { nameWithOwner: this.repo } });
      } catch {}
    }
    this.refresh(cx);
  }

  // Every gh read goes through here: JSON, or a problem a person can act on.
  read(args, cx, done) {
    cx.spawn(async (cx) => {
      let value = null;
      let problem = null;
      try {
        const r = await exec("gh", args, { timeout: 20000 });
        if (r.code !== 0) problem = explain(r.stderr, r.code);
        else value = JSON.parse(r.stdout);
      } catch (e) {
        problem = explain(String(e), null);
      }
      done(value, problem, cx);
    });
  }

  refresh(cx) {
    // A newer query wins; an older one's late answer is dropped in its callback.
    const token = ++this.listToken;
    this.busy = true;
    cx.notify();
    const scope = SCOPES.find((s) => s.id === this.scope) || SCOPES[0];
    const args = ["search", "issues", `--${scope.flag}=@me`, "--limit", String(LIMIT), "--json", FIELDS,
      "--sort", "updated", "--order", "desc"];
    if (this.state !== "any") args.push("--state", this.state);
    this.read(args, cx, (issues, problem, cx) => {
      if (token !== this.listToken) return;
      this.issues = issues || [];
      this.problem = problem;
      this.loadedAt = problem ? this.loadedAt : new Date();
      this.busy = false;
      this.relink();
      cx.notify();
      this.loadPrs(cx);
    });
  }

  relink() {
    this.links = linkWork(this.issues, this.execs, this.prs);
  }

  // Pull requests of the repos with the most issues, one read-only `gh pr list` each. A repo gh cannot
  // read just has no chips; the others are not held back by it.
  loadPrs(cx) {
    const token = ++this.prToken;
    const counts = new Map();
    for (const i of split(this.issues).work.concat(split(this.issues).personal)) {
      const r = i.repository.nameWithOwner;
      counts.set(r, (counts.get(r) || 0) + 1);
    }
    const repos = [...counts].sort((a, b) => b[1] - a[1]).slice(0, PR_REPOS).map(([r]) => r);
    cx.spawn(async (cx) => {
      let failedRepos = 0;
      const lists = await Promise.all(repos.map(async (repo) => {
        try {
          const r = await exec("gh", ["pr", "list", "--repo", repo, "--state", "all", "--limit", "60", "--json", PR_FIELDS], { timeout: 30000 });
          if (r.code !== 0) { failedRepos++; return []; }
          return JSON.parse(r.stdout).map((p) => prOf(repo, p));
        } catch {
          failedRepos++;
          return [];
        }
      }));
      if (token !== this.prToken) return;
      this.prs = lists.flat();
      this.prNote = failedRepos ? `Pull requests unread for ${failedRepos} repo${failedRepos > 1 ? "s" : ""}: "No executor" may list an issue that has one.` : null;
      this.relink();
      cx.notify();
    });
  }

  // hw's executors, from the files the Cockpit reads (props.dir, the work root's `.cockpit`).
  readExecs(cx) {
    const given = props()?.dir;
    if (typeof given !== "string" || !given) { this.execProblem = "No hw state folder is set for this panel."; return; }
    const dir = given.startsWith("~/") ? `${home()}/${given.slice(2)}` : given;
    cx.spawn(async (cx) => {
      let problem = null;
      let texts = [];
      try {
        const names = (await fs.readdir(dir)).filter((n) => n.endsWith(".json"));
        texts = (await Promise.all(names.map((n) => readTextFile(`${dir}/${n}`).catch(() => null)))).filter((t) => t !== null);
      } catch (e) {
        problem = `hw state unreadable: ${String(e).slice(0, 120)}`;
      }
      const { rows, fresh } = executors(texts, Date.now());
      if (!problem && fresh === 0) problem = "No live hw state: who works on what cannot be told.";
      const changed = JSON.stringify(rows) !== JSON.stringify(this.execs) || problem !== this.execProblem;
      this.execs = rows;
      this.execFresh = fresh;
      this.execProblem = problem;
      if (changed) { this.relink(); cx.notify(); }
    });
  }

  viewsPath() {
    return `${appHome()}/data/foreman-issues/views.json`;
  }

  loadStore(cx) {
    cx.spawn(async (cx) => {
      try {
        this.storeText = await readTextFile(this.viewsPath());
        this.store = parseStore(this.storeText);
        if (this.store.bad) this.saveNote = "The saved views file is not readable; saving will replace it.";
      } catch (e) {
        this.saveNote = `Saved views could not be read: ${String(e).slice(0, 100)}`;
      }
      cx.notify();
    });
  }

  // Writes the store; a stale snapshot (the file changed under us) is reported, never overwritten silently.
  persist(cx) {
    if (this.store.bad) return; // a file that is not ours is replaced only by a person's Save (saveView clears `bad`)
    cx.spawn(async (cx) => {
      const text = serialize(this.store);
      try {
        await fs.mkdir(`${appHome()}/data/foreman-issues`, { recursive: true }).catch(() => {});
        await writeTextFile(this.viewsPath(), text, this.storeText);
        this.storeText = text;
        this.saveNote = null;
      } catch (e) {
        this.saveNote = `Not saved: ${String(e).slice(0, 120)}`;
      }
      cx.notify();
    });
  }

  // FILTER and DISPLAY as the screen has them now.
  filterNow() {
    return { group: this.group, scope: this.scope, state: this.state, repo: this.repo, work: this.work, text: this.filter.trim() };
  }
  displayNow() {
    return { grouping: this.grouping, order: this.order };
  }

  openView(v, cx) {
    const scopeOrState = v.filter.scope !== this.scope || v.filter.state !== this.state;
    this.group = v.filter.group; this.scope = v.filter.scope; this.state = v.filter.state; this.repo = v.filter.repo;
    this.work = v.filter.work; this.filter = v.filter.text; this.input.set_value(v.filter.text);
    this.grouping = v.display.grouping; this.order = v.display.order;
    this.naming = false;
    if (scopeOrState) this.refresh(cx); // scope and state are gh's query, the rest filters what it returned
    else cx.notify();
  }

  saveView(cx) {
    const r = save(this.store, this.nameInput.value(), this.filterNow(), this.displayNow());
    if (r.error) { this.saveNote = r.error; cx.notify(); return; }
    this.store = r.store;
    this.naming = false;
    this.nameInput.set_value("");
    this.persist(cx);
  }

  // Asks the lane's brainer to brief and dispatch the issue, through channel-send. Nothing is dispatched here.
  handOff(issue, cx) {
    const key = `${issue.repository.nameWithOwner}#${issue.number}`;
    const { lane, reason } = offer(issue);
    if (!lane) { this.sent[key] = { state: "failed", text: reason }; cx.notify(); return; }
    this.sent[key] = { state: "busy", text: "Handing over…" };
    cx.notify();
    const text = message(issue, this.detail);
    cx.spawn(async (cx) => {
      let result;
      let argv = null;
      try { // before anything is sent: a failure here is "not delivered", never "unknown"
        const list = await exec("herdr", ["pane", "list"], { timeout: 15000 });
        const pane = list.code === 0 ? brainerPane(list.stdout, lane) : null;
        if (pane) argv = deliveryArgs(pane, text);
        else { // under the app's own core a brainer is an `hc` terminal, and `herdr pane list` finds no server
          const cores = await hc(["ls", "--json", "--label", "label=brain"]).catch(() => null);
          const terminal = cores && cores.code === 0 ? brainerTerminal(cores.stdout, lane) : null;
          if (terminal) argv = deliveryArgsHc(terminal, text);
          else result = { state: "failed", text: list.code === 0 || (cores && cores.code === 0) ? `No ${lane} brainer is open.` : `The brainers could not be listed: ${listProblem(list)}` };
        }
      } catch (e) {
        result = { state: "failed", text: `The brainers could not be listed: ${String(e).slice(0, 100)}` };
      }
      if (argv) {
        try {
          const sent = await exec("channel-send", argv, { timeout: SEND_TIMEOUT_MS });
          result = outcome(sent.code, sent.stderr || sent.stdout);
        } catch (e) {
          result = thrown(e); // the send itself was cut off: it may have landed
        }
      }
      this.sent[key] = { state: result.state, text: result.text };
      if (result.state === "delivered") { this.store = markHanded(this.store, key, Date.now()); this.persist(cx); }
      cx.notify();
    });
  }

  preview(issue, cx) {
    const token = ++this.previewToken;
    this.selected = issue;
    this.detail = null;
    this.detailProblem = null;
    this.previewBusy = true;
    cx.notify(); // the preview opens now; its body fills in when gh answers
    this.read(["issue", "view", String(issue.number), "--repo", issue.repository.nameWithOwner,
      "--json", DETAIL_FIELDS], cx, (detail, problem, cx) => {
      if (token !== this.previewToken) return;
      this.detail = detail;
      this.detailProblem = problem;
      this.previewBusy = false;
      cx.notify();
    });
  }

  back(cx) {
    this.previewToken++;
    this.selected = null;
    this.detail = null;
    this.detailProblem = null;
    this.previewBusy = false;
    cx.notify();
  }

  // The button works even from a pane aimed by props, where no url came with it.
  issueUrl(issue) {
    return (this.detail && this.detail.url) || issue.url ||
      `https://github.com/${issue.repository.nameWithOwner}/issues/${issue.number}`;
  }

  pill(id, label, active, t, choose) {
    return button(`issue-pill-${id}`, label, t, active).on_click((_e, cx) => { if (!active) choose(cx); });
  }

  stateDot(open, t) {
    return status(open ? t.working : t.dim, open ? "open" : "closed").text_size(TEXT.label).text_color(t.muted);
  }

  // A repo's header under All repos: D's band and G's row from tokens.js; C's is a quiet label.
  repoHead(look, t, { name, count }) {
    return groupHead(look, t, name, count, "") ?? h_flex().flex_none().gap(SPACE.xs).px(SPACE.sm).pt(SPACE.sm).pb(2)
      .text_size(TEXT.label).text_color(t.muted).child(name).child(div().text_color(t.dim).child(String(count)));
  }

  // The chips of an issue: the executor on it (hw's state) and its pull request; an issue nobody works on has none.
  chips(issue, t) {
    const key = `${issue.repository.nameWithOwner}#${issue.number}`;
    return chipsOf(this.links.get(key)).map((c) => {
      const color = c.kind === "executor" ? colorOf(kindOf(c.attention), t)
        : { pass: t.ansi2, fail: t.blocked, pending: t.working, none: t.dim, merged: t.ansi5 }[c.tone];
      return status(color, c.text).id(`chip-${c.id}-${key}`).text_size(TEXT.label).text_color(t.muted);
    });
  }

  // `shown`: {state, numW} — the state filter, so a row does not repeat it; the #number column's width.
  row(issue, t, look, shown) {
    const closed = issue.state !== "open";
    const num = `#${issue.number}`;
    const id = `issue-${issue.repository.nameWithOwner}#${issue.number}`;
    const title = div().flex_1().min_w(0).truncate().text_color(closed ? t.muted : t.foreground).child(issue.title);
    const pick = (_e, cx) => this.preview(issue, cx);
    if (look.id === "c") {
      return listRow(look, t, id).on_click(pick)
        .child(div().flex_none().w(shown.numW).text_size(TEXT.label).text_color(t.dim).child(num))
        .child(title)
        .when(showsState(shown.state), (el) => el.child(this.stateDot(!closed, t)))
        .children(this.chips(issue, t))
        .child(div().flex_none().text_size(TEXT.label).text_color(t.dim).child(ago(issue.updatedAt)));
    }
    // D and G: Linear's and Zed's open circle; a closed issue is a quiet filled one (the loud color is what waits on you).
    // The circle stays under Open and Closed too: it is the look's 14 px row mark, not text.
    const glyph = div().flex_none().w(14).text_center().text_size(12).text_color(closed ? t.dim : look.id === "g" ? t.ansi2 : t.working).child(closed ? "●" : "○");
    if (look.id === "d") {
      return listRow(look, t, id).on_click(pick).child(glyph)
        .child(div().flex_none().w(shown.numW).text_size(12).text_color(t.dim).child(num)).child(title)
        .children(this.chips(issue, t))
        .child(div().flex_none().text_size(12).text_color(t.dim).child(ago(issue.updatedAt)));
    }
    return listRow(look, t, id, 2).flex_col().items_start().justify_center().gap(1).on_click(pick)
      .child(h_flex().w_full().min_w(0).gap(8).child(glyph).child(title))
      .child(h_flex().pl(22).gap(SPACE.sm).items_center().text_size(12).text_color(t.dim).child(`${num} · ${ago(issue.updatedAt)}`)
        .children(this.chips(issue, t)));
  }

  labelChip(l, t) {
    const c = chip(l.color);
    return div().flex_none().px(SPACE.xs + 2).h(18).flex().items_center().rounded(9).border_1()
      .border_color(c ? c.line : t.border).bg(c ? c.bg : t.selected).text_color(c ? c.fg : t.muted).child(l.name);
  }

  detailView(t) {
    const issue = this.selected;
    const d = this.detail;
    const key = `${issue.repository.nameWithOwner}#${issue.number}`;
    const head = bar(t).pl(SPACE.xs)
      .child(button("issue-back", "←", t).on_click((_e, cx) => this.back(cx)))
      .child(div().flex_1().min_w(0).truncate().text_size(TEXT.label).text_color(t.muted).child(`${issue.repository.nameWithOwner}#${issue.number}`))
      .when(Boolean(offer(issue).lane), (el) => el.child(button("issue-handoff", "Hand to brainer", t, false)
        .on_click((_e, cx) => { if (this.detail && this.sent[key]?.state !== "busy") this.handOff(issue, cx); })))
      .child(button("issue-github", "Open on GitHub", t).on_click((_e, cx) => cx.open_url(this.issueUrl(issue))));
    const handed = this.sent[key] ?? (this.store.handed[key] ? { state: "delivered", text: `Handed to the brainer ${ago(new Date(this.store.handed[key]).toISOString())} ago.` } : null);
    const handedLine = handed && h_flex().w_full().px(SPACE.md).py(SPACE.xs).gap(SPACE.sm).items_center().flex_none().border_b(1).border_color(t.border).text_size(TEXT.label)
      .text_color(t.muted).child(status({ failed: t.blocked, busy: t.working, unknown: t.dim, delivered: t.ansi2 }[handed.state] ?? t.ansi2, handed.text));
    // The whole title, wrapped: the row that was clicked may have cut it. Drawn while loading and on a failure too.
    const title = div().w_full().text_size(14).font_semibold().text_color(t.foreground).child((d && d.title) || issue.title);
    if (this.detailProblem || !d) {
      return v_flex().w_full().flex_1().min_h(0).child(head).when(Boolean(handedLine), (el) => el.child(handedLine))
        .child(div().px(SPACE.md).pt(SPACE.md).child(title))
        .child(this.detailProblem ? alarm(this.detailProblem.title, this.detailProblem.hint, t)
          : div().p(SPACE.md).text_color(t.dim).child(this.previewBusy ? "Reading the issue…" : "Nothing loaded."));
    }
    const comments = d.comments || [];
    const shown = comments.slice(-COMMENTS);
    const closed = String(d.state).toLowerCase() !== "open";
    return v_flex().w_full().flex_1().min_h(0).child(head).when(Boolean(handedLine), (el) => el.child(handedLine))
      .child(v_flex().id("issue-detail").flex_1().min_h(0).p(SPACE.md).gap(SPACE.sm).overflow_y_scrollbar()
        .child(title)
        .child(h_flex().w_full().gap(SPACE.sm).items_center().flex_wrap().text_size(TEXT.label)
          .child(this.stateDot(!closed, t))
          .child(div().font_semibold().text_color(t.foreground).child(d.author ? d.author.login : "?"))
          .child(div().text_color(t.dim).child(ago(issue.updatedAt)))
          .children((d.labels || []).map((l) => this.labelChip(l, t))))
        .child(markdown(d.body || "_(no description)_", "issue-body", t))
        .when(comments.length > shown.length, (el) => el.child(div().text_size(TEXT.label).text_color(t.dim)
          .child(`${comments.length - shown.length} earlier comments not shown`)))
        .children(shown.map((c, i) => v_flex().w_full().min_w(0).gap(SPACE.sm).pt(SPACE.md).border_t(1).border_color(t.border)
          .child(h_flex().gap(SPACE.sm).items_center().text_size(TEXT.label)
            .child(div().font_semibold().text_color(t.foreground).child(c.author ? c.author.login : "?"))
            .child(div().text_color(t.dim).child(ago(c.createdAt))))
          .child(markdown(c.body || "", `issue-comment-${i}`, t)))));
  }

  render() {
    const t = theme();
    const look = lookOf(props());
    const q = this.filter.trim().toLowerCase();
    const groups = split(this.issues);
    const mine = groups[this.group];
    const repos = mine.map((i) => i.repository.nameWithOwner)
      .filter((r, i, all) => all.indexOf(r) === i).sort();
    const repo = this.repo === "all" || repos.includes(this.repo) ? this.repo : "all";
    const rows = ordered(mine
      .filter((i) => repo === "all" || i.repository.nameWithOwner === repo)
      .filter((i) => matchesWork(this.work, this.links.get(`${i.repository.nameWithOwner}#${i.number}`)))
      .filter((i) => !q || `${i.repository.nameWithOwner} #${i.number} ${i.title}`.toLowerCase().includes(q)), this.order);
    const labels = repoLabels(repos);
    const shown = { state: this.state, numW: numWidth(rows) };
    const count = headCount({ shown: rows.length, inGroup: mine.length, fetched: this.issues.length, limit: LIMIT });
    const note = headStatus({ busy: this.busy, shown: rows.length, loadedAt: this.loadedAt });
    // The header folds into the search row; the three scopes share one row, a wider gap between them,
    // each kept whole when the panel is too narrow (a scope wraps, never a pill of it); repos keep their own row.
    const pills = (items) => h_flex().flex_none().gap(SPACE.xs).items_center().children(items);
    const tag = (text) => div().flex_none().text_size(TEXT.label).text_color(t.dim).child(text);
    const current = activeView(this.store, this.filterNow(), this.displayNow());
    // Views: the saved combinations (filter and display together), the lit one is the screen as it stands.
    const views = h_flex().w_full().gap(SPACE.xs).px(SPACE.sm).items_center().flex_wrap()
      .child(tag("Views"))
      .children(this.store.views.map((v, i) => this.pill(`view-${i}`, v.name, current === v.name, t, (cx) => this.openView(v, cx))))
      .child(this.naming
        ? h_flex().flex_none().gap(SPACE.xs).items_center()
          .child(Input.new(this.nameInput).w(140).h(22).px(SPACE.sm).rounded(RADIUS).border_1().border_color(t.border).bg(t.background).text_color(t.foreground))
          .child(button("view-save", "Save", t).on_click((_e, cx) => this.saveView(cx)))
          .child(button("view-cancel", "Cancel", t).on_click((_e, cx) => { this.naming = false; cx.notify(); }))
        : button("view-new", "Save view", t).on_click((_e, cx) => { this.naming = true; cx.notify(); }))
      .when(current !== null && !this.naming, (el) => el.child(button("view-delete", "Delete view", t)
        .on_click((_e, cx) => { this.store = remove(this.store, current); this.persist(cx); cx.notify(); })));
    // Filter (who works on it) and display (how it is drawn) apart: the first is saved in a view's filter, the second in its display.
    const lens = h_flex().w_full().px(SPACE.sm).items_center().flex_wrap().gap_x(SPACE.md + SPACE.xs).gap_y(SPACE.xs)
      .child(pills(WORK.map((w) => this.pill(`work-${w.id}`, w.label, this.work === w.id, t, (cx) => { this.work = w.id; cx.notify(); }))))
      .child(pills(GROUPINGS.map((g) => this.pill(`grouping-${g.id}`, g.label, this.grouping === g.id, t, (cx) => { this.grouping = g.id; cx.notify(); }))))
      .child(pills(ORDERS.map((o) => this.pill(`order-${o.id}`, o.label, this.order === o.id, t, (cx) => { this.order = o.id; cx.notify(); }))));
    const list = v_flex().flex_1().min_h(0).gap(SPACE.xs).pb(SPACE.sm)
      .child(h_flex().w_full().px(SPACE.sm).pt(SPACE.sm).gap(SPACE.sm).items_center()
        .child(Input.new(this.input).flex_1().h(ROW).px(SPACE.sm).rounded(RADIUS)
          .border_1().border_color(t.border).bg(t.background).text_color(t.foreground))
        .when(count !== null, (el) => el.child(div().flex_none().text_size(TEXT.label).text_color(t.dim).child(count)))
        .when(note !== null, (el) => el.child(div().flex_none().text_size(TEXT.label).text_color(t.dim).child(note)))
        .child(button("issues-refresh", "Refresh", t).on_click((_e, cx) => this.refresh(cx))))
      .child(h_flex().w_full().px(SPACE.sm).items_center().flex_wrap().gap_x(SPACE.md + SPACE.xs).gap_y(SPACE.xs)
        .child(pills(GROUPS.map((g) => this.pill(`group-${g.id}`, `${g.label} ${groups[g.id].length}`, this.group === g.id, t,
          (cx) => { this.group = g.id; this.repo = "all"; cx.notify(); }))))
        .child(pills(SCOPES.map((s) => this.pill(s.id, s.label, this.scope === s.id, t, (cx) => { this.scope = s.id; this.refresh(cx); }))))
        .child(pills(STATES.map((s) => this.pill(`state-${s.id}`, s.label, this.state === s.id, t,
          (cx) => { this.state = s.id; this.refresh(cx); })))))
      .child(h_flex().w_full().gap(SPACE.xs).px(SPACE.sm).items_center().flex_wrap()
        .child(this.pill("repo-all", "All repos", repo === "all", t, (cx) => { this.repo = "all"; cx.notify(); }))
        .children(repos.map((r) => this.pill(`repo-${r}`, labels.get(r),
          repo === r, t, (cx) => { this.repo = r; cx.notify(); }))))
      .child(lens)
      .child(views)
      .when(Boolean(this.saveNote), (el) => el.child(div().px(SPACE.sm).text_size(TEXT.label).text_color(t.blocked).child(this.saveNote)))
      .when(Boolean(this.prNote), (el) => el.child(div().px(SPACE.sm).text_size(TEXT.label).text_color(t.dim).child(this.prNote)))
      .when(Boolean(this.execProblem), (el) => el.child(div().px(SPACE.sm).text_size(TEXT.label).text_color(t.dim).child(this.execProblem)))
      .when(Boolean(this.problem), (el) => el.child(alarm(this.problem.title, this.problem.hint, t)))
      .child(v_flex().id("issues-list").flex_1().min_h(0).when(look.id === "c", (el) => el.px(SPACE.xs)).overflow_y_scrollbar()
        .when(rows.length === 0 && !this.problem, (el) => el.child(div().px(SPACE.sm).py(SPACE.xs).text_color(t.dim)
          .child(this.busy ? "Reading issues…" : mine.length ? "Nothing matches the filter." : "No issues here.")))
        .children((this.grouping === "none" ? [{ head: null, rows }] : byRepo(rows, repo, labels)).flatMap((g) =>
          [...(g.head ? [this.repoHead(look, t, g.head)] : []), ...g.rows.map((i) => this.row(i, t, look, shown))])));
    return v_flex().id("foreman-issues").size_full().min_h(0).bg(t[look.dock]).text_size(TEXT.body).text_color(t.foreground)
      .child(this.selected ? this.detailView(t) : list);
  }

  async close() {
    this.input?.release();
  }
}
