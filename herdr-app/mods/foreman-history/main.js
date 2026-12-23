// What a finished or dead executor did, without opening its transcript. Read-only: the list is what
// hw recorded (`.hw/<run>/receipt.jsonl` under the work and archive roots), a run opens into its
// timeline (the vendor's session file, condensed through jq where it lives), and nothing here
// dispatches: a panel hands work to the brainer, the brainer dispatches.
import { View, div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { exec, home, panes, props, readTextFile, run, theme } from "herdr";
import { ago, byLane, COMMITS_SCRIPT, commitArgs, duration, ENV_SCRIPT, finished, kindOfOutcome, laneRoots, LIST_SCRIPT, listArgs, metaLine, parseCommits, parseRuns } from "./runs.js";
import { CLAUDE_FILTER, condense, DETAIL_SCRIPT, parseDetail, PI_FILTER, SESSION_SCRIPT } from "./timeline.js";
import { alarm, bar, button, colorOf, dot, groupHead, listRow, lookOf, mark, SPACE, TEXT } from "./tokens.js";

const SPIN = ["⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"];
const LIMIT = 300; // the newest runs; older ones are in the archive's folders
// By hand: the app's runtime ignores toLocale*String's options and draws "07:01: 00 AM".
const pad = (n) => String(n).padStart(2, "0");
const clock = (ms) => (ms === null || ms === undefined ? "" : `${pad(new Date(ms).getHours())}:${pad(new Date(ms).getMinutes())}`);
const day = (ms) => `${pad(new Date(ms).getMonth() + 1)}-${pad(new Date(ms).getDate())}`;
// What each note of a step is, in the theme's own colors.
const NOTE = { commit: "working", ask: "waits", ruling: "waits", report: "waits", prompt: "idle", test: "idle", error: "blocked" };

export default class History extends View {
  init(_props, cx) {
    this.runs = [];
    this.loadedAt = null;
    this.error = null;
    this.lanesError = null;
    this.busy = false;
    this.open = null;
    this.details = {}; // run id -> { state: "loading"|"ok"|"failed", brief, steps, asks, rulings, files, error }
    this.refresh(cx);
  }

  roots() {
    const p = props() ?? {};
    // The three trees. A layout names them (props); these are a default install's.
    const tilde = (s) => (s.startsWith("~/") ? `${home()}${s.slice(1)}` : s);
    const brain = p.brain ?? tilde("~/brain");
    return { work: p.work ?? tilde("~/work"), archive: p.archive ?? tilde("~/archive"), repo: p.repo ?? brain, brain };
  }

  // Where hw keeps the product lanes' worktrees: its own table (projects.json), not a guessed path. A table that cannot be
  // read is said, and the work/ and archive/ runs still list.
  async lanes(roots) {
    try {
      const raw = await readTextFile(`${roots.brain}/projects.json`);
      if (raw === null) throw new Error(`no ${roots.brain}/projects.json`);
      const table = JSON.parse(raw);
      const vars = [...new Set(Object.values(table.lanes ?? {}).map((l) => l?.checkout_var).filter(Boolean))];
      const env = {};
      if (vars.length) {
        const r = await exec("sh", ["-c", ENV_SCRIPT, "sh", ...vars], { timeout: 10000 });
        for (const line of String(r.stdout).split("\n")) {
          const [k, ...v] = line.split("\t");
          if (k && v.join("\t")) env[k] = v.join("\t");
        }
      }
      this.lanesError = null;
      return laneRoots(table, { home: home(), work: roots.work, brain: roots.brain, env });
    } catch (e) {
      this.lanesError = `product lanes not listed: ${String(e.message ?? e).slice(0, 160)}`;
      return [];
    }
  }

  refresh(cx) {
    if (this.busy) return;
    this.busy = true;
    cx.notify();
    cx.spawn(async (cx) => {
      const roots = this.roots();
      try {
        roots.lanes = await this.lanes(roots);
        const r = await exec("sh", ["-c", LIST_SCRIPT, "sh", ...listArgs(roots)], { timeout: 60000 });
        if (r.code !== 0 && !r.stdout) throw new Error(String(r.stderr).trim().split("\n").pop() || `exit ${r.code}`);
        // A run with no report whose worktree has a pane is running, not history.
        const live = new Set(panes().map((p) => p.cwd).filter(Boolean));
        const runs = parseRuns(r.stdout, roots).filter((x) => finished(x, live)).slice(0, LIMIT);
        this.runs = runs;
        this.error = null;
        this.loadedAt = Date.now();
        // A pane may name the run to show: `props: { open: "<lane>/<task>/<run>" }`, or `<lane>/<task>` for its newest.
        const want = props()?.open;
        const hit = !this.open && want && runs.find((x) => x.id === want || x.id.startsWith(`${want}/`));
        if (hit) this.select(hit, cx);
        cx.notify();
        // Commits come after the list: one git per run, and the rows are readable without them.
        const c = await exec("sh", ["-c", COMMITS_SCRIPT, "sh", ...commitArgs(runs, roots.repo)], { timeout: 120000 }).catch(() => null);
        if (c) {
          const counts = parseCommits(c.stdout);
          for (const x of runs) x.commits = counts[x.id] ?? null;
        }
      } catch (e) {
        this.error = String(e.message ?? e).slice(0, 240);
      }
      this.busy = false;
      cx.notify();
    });
  }

  select(item, cx) {
    this.open = item;
    cx.notify();
    if (this.details[item.id]?.state === "ok") return;
    this.details[item.id] = { state: "loading" };
    cx.spawn(async (cx) => {
      const d = { state: "ok", brief: null, steps: [], asks: [], rulings: [], files: [], error: null };
      try {
        const side = await exec("sh", ["-c", DETAIL_SCRIPT, "sh", item.runDir, item.dir], { timeout: 20000 });
        Object.assign(d, parseDetail(side.stdout));
        const pi = item.vendor === "pi";
        const s = await exec("sh", ["-c", SESSION_SCRIPT, "sh", pi ? "pi" : "claude", item.dir, item.sessionId ?? "", pi ? PI_FILTER : CLAUDE_FILTER], { timeout: 60000 });
        if (s.code !== 0) d.error = String(s.stderr).trim().split("\n").pop() || `exit ${s.code}`;
        else Object.assign(d, condense(s.stdout));
      } catch (e) {
        d.error = String(e.message ?? e).slice(0, 200);
      }
      this.details[item.id] = d;
      cx.notify();
    });
  }

  back(cx) {
    this.open = null;
    cx.notify();
  }

  // One run, as the list draws it: its outcome's mark, the task, how long ago, and its facts under it.
  row(look, t, item, i) {
    const kind = kindOfOutcome(item.outcome);
    return listRow(look, t, `run-${i}`, 2).h(44).on_click((_e, cx) => this.select(item, cx))
      .child(mark(look, kind, t))
      .child(v_flex().flex_1().min_w(0).gap(1).justify_center()
        .child(div().truncate().child(item.task))
        .child(div().truncate().text_size(TEXT.label).text_color(t.dim).child(metaLine(item))))
      .child(div().flex_none().text_size(look.id === "c" ? TEXT.label : 12).text_color(t.dim).child(ago(item.start)));
  }

  listBody(t) {
    const look = lookOf(props());
    if (!this.runs.length) {
      if (this.busy) return this.notice("Reading runs…", t);
      return this.notice(this.error ? "Could not read the runs." : "No finished runs.", t, this.error);
    }
    const groups = byLane(this.runs);
    let n = 0;
    const body = [];
    for (const g of groups) {
      body.push(groupHead(look, t, g.lane, g.rows.length, "newest ↓")
        ?? div().flex_none().px(SPACE.sm).pt(SPACE.md).pb(SPACE.xs).text_size(TEXT.label).text_color(t.dim).child(`${g.lane}  ${g.rows.length}`));
      for (const r of g.rows) body.push(this.row(look, t, r, n++));
    }
    return v_flex().flex_1().min_h(0)
      .when(Boolean(this.error), (el) => el.child(alarm("Could not refresh.", this.error, t)))
      .when(Boolean(this.lanesError), (el) => el.child(alarm("Some lanes are missing.", this.lanesError, t)))
      .child(v_flex().id("history-list").flex_1().min_h(0).overflow_y_scrollbar().when(look.id === "c", (e) => e.p(SPACE.xs)).children(body));
  }

  notice(title, t, detail = null) {
    return v_flex().flex_1().min_h(0).p(SPACE.md).gap(SPACE.xs)
      .child(div().text_size(TEXT.body).text_color(t.muted).child(title))
      .when(Boolean(detail), (el) => el.child(div().text_size(TEXT.label).text_color(t.dim).child(detail)));
  }

  head(t, label) {
    return div().flex_none().px(SPACE.md).pt(SPACE.md).pb(SPACE.xs).text_size(TEXT.label).text_color(t.dim).child(label);
  }

  step(t, s, i) {
    const tools = s.tools.map(([n, c]) => (c > 1 ? `${n} ${c}` : n)).join(" · ");
    return h_flex().flex_none().w_full().min_w(0).px(SPACE.md).py(SPACE.xs).gap(SPACE.sm).items_start()
      .child(div().flex_none().w(40).text_size(TEXT.label).text_color(t.dim).child(clock(s.at)))
      .child(v_flex().flex_1().min_w(0).gap(2)
        .when(Boolean(s.text), (el) => el.child(div().child(s.text)))
        .when(Boolean(tools), (el) => el.child(div().text_size(TEXT.label).text_color(t.dim).child(tools)))
        .children(s.notes.map((n) => h_flex().min_w(0).gap(SPACE.sm).items_start().text_size(TEXT.label)
          .child(div().mt(4).child(dot(colorOf(NOTE[n.kind] ?? "idle", t))))
          .child(div().flex_1().min_w(0).text_color(t.muted).child(`${n.kind === "prompt" || n.kind === "error" ? "" : n.kind + "  "}${n.text}`)))));
  }

  detailBody(t) {
    const item = this.open, d = this.details[item.id];
    const look = lookOf(props());
    const kind = kindOfOutcome(item.outcome);
    const facts = [item.outcome, duration(item), item.model, item.commits === null ? null : `${item.commits} commits`, `${day(item.start)} ${clock(item.start)}`]
      .filter((x) => x && x !== "—").join(" · ");
    const body = [
      h_flex().flex_none().px(SPACE.md).py(SPACE.sm).gap(SPACE.sm).items_center().text_size(TEXT.label).text_color(t.muted)
        .child(mark(look, kind, t)).child(div().flex_1().min_w(0).child(facts)),
    ];
    if (!d || d.state === "loading") body.push(this.notice("Reading the session…", t));
    else {
      if (d.error) body.push(alarm("The session could not be read.", `${d.error} — the report and artifacts below come from the receipt.`, t));
      if (d.brief) body.push(this.head(t, "Brief"), div().px(SPACE.md).pb(SPACE.sm).text_color(t.muted).child(d.brief.length > 700 ? d.brief.slice(0, 699) + "…" : d.brief));
      if (d.steps.length) {
        body.push(this.head(t, `Timeline  ${d.steps.length}`));
        d.steps.slice(0, 400).forEach((s, i) => body.push(this.step(t, s, i)));
      }
      const marks = [
        ...d.asks.map((a) => ({ at: a.at, kind: "ask", text: `ask ${a.n} ${a.state ?? ""}`.trim() })),
        ...d.rulings.map((r) => ({ at: r.at, kind: "ruling", text: r.text ?? `ruling via ${r.via ?? "—"}` })),
      ].sort((a, b) => (a.at ?? 0) - (b.at ?? 0));
      // The timeline already carries the asks and rulings the session shows; the receipt's own lines stand in when it does not.
      const inTimeline = d.steps.some((x) => x.notes.some((n) => n.kind === "ask" || n.kind === "ruling"));
      if (marks.length && !inTimeline) {
        body.push(this.head(t, "Asks and rulings"));
        for (const m of marks) body.push(h_flex().flex_none().w_full().min_w(0).px(SPACE.md).py(2).gap(SPACE.sm).items_start()
          .child(div().flex_none().w(40).text_size(TEXT.label).text_color(t.dim).child(clock(m.at)))
          .child(div().mt(4).child(dot(colorOf(NOTE[m.kind], t))))
          .child(div().flex_1().min_w(0).text_size(TEXT.label).text_color(t.muted).child(m.text)));
      }
    }
    body.push(this.head(t, "Report"), div().px(SPACE.md).pb(SPACE.sm).text_color(item.summary ? t.foreground : t.dim).child(item.summary || "No report."));
    if (d?.files?.length) {
      body.push(this.head(t, `Artifacts  ${d.files.length}`));
      d.files.forEach((f, i) => body.push(h_flex().id(`file-${i}`).flex_none().w_full().min_w(0).h(ROWH).px(SPACE.md).items_center().cursor_pointer()
        .hover((s) => s.bg(t.hover)).text_color(t.muted)
        // The viewer is a pane the app cannot open by itself: a split to the right, as `fv` does.
        .on_click(() => run("pane.split", { direction: "right", mod: "foreman-viewer", props: { file: `${item.dir}/.artifacts/${f}` } }))
        .child(div().flex_1().min_w(0).truncate().child(f))));
    }
    return v_flex().id("history-detail").flex_1().min_h(0).overflow_y_scrollbar().children(body);
  }

  header(t) {
    if (this.open) {
      return bar(t).pl(SPACE.xs)
        .child(button("history-back", "←", t).on_click((_e, cx) => this.back(cx)))
        .child(div().flex_1().min_w(0).truncate().font_semibold().child(this.open.task))
        .child(div().flex_none().text_size(TEXT.label).text_color(t.dim).child(this.open.lane));
    }
    return bar(t).gap(SPACE.xs)
      .child(div().flex_none().font_semibold().child("History"))
      .child(div().flex_1().text_size(TEXT.label).text_color(t.dim).child(this.runs.length ? String(this.runs.length) : ""))
      .child(button("history-refresh", this.busy ? div().frames(SPIN, 90) : "↻", t).on_click((_e, cx) => this.refresh(cx)));
  }

  render(_cx) {
    const t = theme();
    return v_flex().id("foreman-history").size_full().min_h(0).overflow_hidden().bg(t[lookOf(props()).dock]).text_color(t.foreground).text_size(TEXT.body)
      .child(this.header(t))
      .child(this.open ? this.detailBody(t) : this.listBody(t));
  }
}
const ROWH = 26;
