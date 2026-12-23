// Ports and resources: per live executor, its ports, whether each is listening, and what its
// process tree costs; the machine's load and free memory above them with the load cap.
// The data is hw's own (state files, the run's env); model.js reads it, this draws it.
// Nothing here starts, stops or changes anything: a click only focuses the executor's terminal.

import { View, div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { exec, hc, home, props, readTextFile, run, terminals, theme } from "herdr";
import * as fs from "fs/promises";
import { bytes, bytesOf, envCandidates, inside, machine, measure, parseEnv, parseCwds, parseListeners, parseLoad, parseMemory, parsePs, percent, rowsOf, workdirOf } from "./model.js";
import { alarm, dot, groupHead, kindOf, listRow, lookOf, mark, SPACE, TEXT } from "./tokens.js";

const BEAT = 5000;
const ps = () => exec("/bin/ps", ["-axo", "pid=,ppid=,pcpu=,rss=,comm="], { timeout: 10000 });
const listening = () => exec("/usr/sbin/lsof", ["-nP", "-iTCP", "-sTCP:LISTEN", "-F", "pcn"], { timeout: 10000 });
const sysctl = (key) => exec("/usr/sbin/sysctl", ["-n", key], { timeout: 5000 });
const workdirs = () => exec("/usr/sbin/lsof", ["-nP", "-a", "-d", "cwd", "-F", "pn"], { timeout: 10000 });
const vmStat = () => exec("/usr/bin/vm_stat", [], { timeout: 5000 });

export default class Ports extends View {
  init(_props, cx) {
    this.groups = [];
    this.strip = null;
    this.error = null;
    this.reading = false;
    this.envs = new Map(); // run -> ports: hw writes a run's env once
    this.pids = new Map(); // pane -> its process: a terminal keeps its pid
    this.total = null; // the machine's memory, asked once
    this.refresh(cx);
    cx.timer.every(BEAT, (cx) => this.refresh(cx));
  }

  folder() {
    const dir = props()?.dir;
    if (typeof dir !== "string" || !dir) throw new Error("the layout must pass props.dir (the cockpit state folder)");
    return dir.startsWith("~/") ? `${home()}/${dir.slice(2)}` : dir;
  }

  refresh(cx) {
    if (this.reading) return;
    this.reading = true;
    cx.spawn(async (cx) => {
      try {
        await this.read();
        this.error = null;
      } catch (e) {
        this.error = String(e?.message ?? e);
      }
      this.reading = false;
      cx.notify();
    });
  }

  // The pane's process and folder: `hc get` says them (the terminal list does not), once per terminal.
  async paneInfo(address) {
    const known = this.pids.get(address);
    if (known && (known.pid !== null || Date.now() - known.at < 60000)) return known;
    const r = await hc(["get", "--json", address]).catch(() => null);
    let got = {};
    try { got = r?.code === 0 ? JSON.parse(r.stdout) : {}; } catch {}
    const info = { pid: got.pid ?? null, cwd: typeof got.cwd === "string" ? got.cwd : null, at: Date.now() };
    this.pids.set(address, info); // a pane the core cannot resolve is asked again in a minute
    return info;
  }

  // The run's workdir and ports: its env file, found where hw wrote it.
  async runOf(r, pane, dir) {
    const known = this.envs.get(r.run);
    if (known) return known;
    for (const c of envCandidates(pane.cwd, dir, r)) {
      const text = await readTextFile(c.env).catch(() => null);
      if (text !== null) {
        const found = { workdir: c.dir, ports: parseEnv(text) };
        this.envs.set(r.run, found);
        return found;
      }
    }
    return { workdir: pane.cwd ?? workdirOf(dir, r), ports: [] };
  }

  async read() {
    const dir = this.folder();
    const now = Date.now();
    const lanes = new Map();
    for (const name of await fs.readdir(dir).catch(() => [])) {
      if (!name.endsWith(".json")) continue;
      for (const r of rowsOf(await readTextFile(`${dir}/${name}`).catch(() => null) ?? "", now)) {
        if (!lanes.has(r.project)) lanes.set(r.project, []);
        lanes.get(r.project).push(r);
      }
    }
    const [psOut, lsofOut, cwdOut, loadOut, vm] = await Promise.all([ps().catch(() => null), listening().catch(() => null), workdirs().catch(() => null),
      sysctl("vm.loadavg").catch(() => null), vmStat().catch(() => null)]);
    if (this.total === null) this.total = Number((await sysctl("hw.memsize").catch(() => null))?.stdout) || 0;
    const tables = parsePs(psOut?.stdout ?? "");
    const listeners = parseListeners(lsofOut?.stdout ?? "");
    const cwds = parseCwds(cwdOut?.stdout ?? "");
    const claimed = new Set();
    const groups = [];
    for (const project of [...lanes.keys()].sort()) {
      const rows = [];
      for (const r of lanes.get(project)) {
        const pane = await this.paneInfo(r.pane);
        const found = await this.runOf(r, pane, dir);
        rows.push({ ...r, ...measure(found.ports, [pane.pid, ...inside(cwds, found.workdir)], listeners, tables, claimed) });
      }
      groups.push({ project, rows });
    }
    this.groups = groups;
    this.strip = machine({ load1: parseLoad(loadOut?.stdout ?? ""), memory: parseMemory(vm?.stdout ?? "", this.total),
      executors: groups.reduce((n, g) => n + g.rows.length, 0) });
  }

  // One figure of the machine strip: "load 19.1 / 40"; over its cap the dot is the blocked color.
  figure(label, text, over, t) {
    return h_flex().flex_none().gap(SPACE.xs + 1).items_center().text_size(TEXT.label)
      .child(dot(over ? t.blocked : t.dim)).child(div().text_color(t.dim).child(label)).child(div().text_color(t.foreground).child(text));
  }

  stripView(t) {
    const s = this.strip;
    const load = s.load.value === null ? "—" : s.load.value.toFixed(1);
    return h_flex().w_full().flex_none().flex_wrap().px(SPACE.md).py(SPACE.sm).gap_x(SPACE.md).gap_y(SPACE.xs).border_b(1).border_color(t.border)
      .child(this.figure("load", `${load} / ${s.load.cap}`, s.load.over, t))
      .child(this.figure("executors", `${s.executors.value} / ${s.executors.cap}`, s.executors.over, t))
      .child(this.figure("free", s.memory ? `${bytesOf(s.memory.free)} of ${bytesOf(s.memory.total)}` : "—", false, t));
  }

  // A port: its dot (listening: working's color; not: dim), the label and the number.
  portCell(p, t) {
    return h_flex().flex_none().gap(SPACE.xs + 1).items_center().child(dot(p.live ? t.working : t.dim))
      .child(div().text_color(t.dim).child(p.label)).child(div().text_color(p.live ? t.foreground : t.muted).child(String(p.port)));
  }

  row(r, t, look) {
    const kind = kindOf(r.attention);
    const target = terminals().find((x) => x.address === r.pane)?.address ?? null;
    const cost = r.procs === 0 ? "—" : `${percent(r.cpu)} · ${bytes(r.rss)}`;
    return listRow(look, t, `ports-${r.id}`, 2).h(44).flex_col().items_start().justify_center().gap(1)
      .when(target !== null, (e) => e.on_click(() => run("pane.focus", { terminal: target })))
      .child(h_flex().w_full().min_w(0).gap(SPACE.sm).items_center().child(mark(look, kind, t))
        .child(div().flex_1().min_w(0).truncate().text_color(t.foreground).child(r.task))
        .child(div().flex_none().text_size(TEXT.label).text_color(t.muted).child(cost)))
      .child(h_flex().w_full().min_w(0).pl(22).gap(SPACE.md).text_size(TEXT.label).flex_wrap()
        .children(r.ports.length ? r.ports.map((p) => this.portCell(p, t)) : [div().text_color(t.dim).child("no ports")]));
  }

  render() {
    const t = theme();
    const look = lookOf(props());
    const body = v_flex().id("foreman-ports-list").flex_1().min_h(0).overflow_y_scrollbar()
      .when(this.groups.length === 0 && !this.error, (e) => e.child(div().px(SPACE.md).py(SPACE.sm).text_color(t.dim).child("No executors.")))
      .children(this.groups.flatMap((g) => [
        groupHead(look, t, g.project, g.rows.length, "") ?? h_flex().flex_none().gap(SPACE.xs).px(SPACE.md).pt(SPACE.sm).pb(2)
          .text_size(TEXT.label).text_color(t.muted).child(g.project).child(div().text_color(t.dim).child(String(g.rows.length))),
        ...g.rows.map((r) => this.row(r, t, look)),
      ]));
    return v_flex().id("foreman-ports").size_full().min_h(0).bg(t[look.dock]).text_size(TEXT.body).text_color(t.foreground)
      .when(this.strip !== null, (e) => e.child(this.stripView(t)))
      .when(Boolean(this.error), (e) => e.child(alarm("Ports unreadable", this.error, t)))
      .child(body);
  }
}
