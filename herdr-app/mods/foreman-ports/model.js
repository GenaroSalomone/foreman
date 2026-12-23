// Ports and resources: the pure half of the mod, run under plain node by model.test.mjs.
//
// What hw already knows is read, not rebuilt: the rows are the cockpit state files
// (cockpit/schema.json), the ports are the run's own `.hw/<run>/env` (HW_PORT_WEB, HW_PORT_API,
// HW_AGENT_ENDPOINT), the pane's process is the app's terminal. The machine is asked, not
// remembered: ps, lsof, sysctl, vm_stat.
//
// Taken from the community mods (Apache-2.0, https://github.com/VladTemp27/herdr-mods): the `ps`
// columns and the process-tree sum from `resources/measure.js`, and the `lsof -F pcn` listener
// records from `live-ports/scan.js`. Both are re-written here for hw's rows.

// The machine's load cap (the brainer's rule, read by hand until now): this many live executors, or this load1.
export const CAP = { executors: 10, load1: 40 };
// A state file older than this is a dead writer: its rows are not live executors.
export const FRESH_MS = 60000;

const base = (comm) => comm.split("/").pop() || comm;

// `ps -axo pid=,ppid=,pcpu=,rss=,comm=`: comm is last and may hold spaces.
export function parsePs(out) {
  const procs = new Map();
  const kids = new Map();
  for (const line of String(out).split("\n")) {
    const m = line.match(/^\s*(\d+)\s+(\d+)\s+([\d.]+)\s+(\d+)\s+(.*)$/);
    if (!m) continue;
    const p = { pid: +m[1], ppid: +m[2], cpu: +m[3], rss: +m[4], name: base(m[5]) };
    procs.set(p.pid, p);
    if (!kids.has(p.ppid)) kids.set(p.ppid, []);
    kids.get(p.ppid).push(p.pid);
  }
  return { procs, kids };
}

// CPU (percent of one core) and RSS (KiB) of the trees under `roots`, skipping pids already
// claimed: two executors never both pay for one process.
export function sumTrees(roots, { procs, kids }, claimed = new Set()) {
  const acc = { cpu: 0, rss: 0, procs: 0 };
  const stack = roots.filter((r) => Number.isInteger(r));
  while (stack.length) {
    const pid = stack.pop();
    const p = procs.get(pid);
    if (!p || claimed.has(pid)) continue;
    claimed.add(pid);
    acc.cpu += p.cpu;
    acc.rss += p.rss;
    acc.procs += 1;
    for (const k of kids.get(pid) ?? []) stack.push(k);
  }
  return acc;
}

// `lsof -nP -iTCP -sTCP:LISTEN -F pcn`: p<pid>, c<command>, n<address>. A port -> its listener.
export function parseListeners(out) {
  const byPort = new Map();
  let pid = null;
  let name = null;
  for (const line of String(out).split(/\r?\n/)) {
    const value = line.slice(1);
    if (line[0] === "p") pid = Number(value);
    else if (line[0] === "c") name = value;
    else if (line[0] === "n") {
      const m = value.match(/:(\d+)$/);
      if (m && pid && !byPort.has(Number(m[1]))) byPort.set(Number(m[1]), { pid, name });
    }
  }
  return byPort;
}

// `sysctl -n vm.loadavg`: "{ 19.13 14.65 9.55 }" -> load1, or null.
export function parseLoad(text) {
  const m = String(text).match(/([\d.]+)\s+[\d.]+\s+[\d.]+/);
  return m ? Number(m[1]) : null;
}

// `vm_stat` + the machine's bytes: what a new process can have without swapping (free, inactive, speculative).
export function parseMemory(vmstat, totalBytes) {
  const size = Number(String(vmstat).match(/page size of (\d+) bytes/)?.[1]);
  const pages = (label) => Number(String(vmstat).match(new RegExp(`^Pages ${label}:\\s+(\\d+)`, "m"))?.[1] ?? 0);
  if (!size || !(totalBytes > 0)) return null;
  return { free: (pages("free") + pages("inactive") + pages("speculative")) * size, total: totalBytes };
}

// `lsof -a -d cwd -F pn` (all processes): pid -> working folder.
export function parseCwds(out) {
  const cwds = new Map();
  let pid = null;
  for (const line of String(out).split(/\r?\n/)) {
    if (line[0] === "p") pid = Number(line.slice(1));
    else if (line[0] === "n" && pid) cwds.set(pid, line.slice(1));
  }
  return cwds;
}

// The processes working inside a folder: an executor's tree whatever its vendor, found from the
// workdir hw names, without asking the app's core for its pane.
export const inside = (cwds, dir) => [...cwds].filter(([, c]) => c === dir || c.startsWith(`${dir}/`)).map(([pid]) => pid);

// An executor's folder, the work root's guess, last of envCandidates.
export const workdirOf = (cockpitDir, row) => `${cockpitDir.replace(/\/\.cockpit\/?$/, "")}/${row.project}/${row.task}`;

// The run's env file (`KEY='value'` lines): the three addresses hw hands an executor.
export function parseEnv(text) {
  const get = (key) => String(text).match(new RegExp(`^${key}='([^']*)'`, "m"))?.[1] ?? null;
  const port = (v) => (/^\d+$/.test(v ?? "") ? Number(v) : null);
  const agent = get("HW_AGENT_ENDPOINT")?.match(/:(\d+)\/?$/)?.[1];
  return [["web", port(get("HW_PORT_WEB"))], ["api", port(get("HW_PORT_API"))], ["agent", port(agent)]]
    .filter(([, n]) => n !== null).map(([label, port]) => ({ label, port }));
}

// Where a run's env file may be: hw writes `.hw/<run>/env` in the executor's workdir, and the
// workdir is the pane's cwd or a parent of it (bin/cockpit-state `find_rundir`: up to 12 parents).
// A lane keeps its tasks where it likes (`<checkout>/.worktrees/<task>`, say), so the work
// root's `<project>/<task>` is only the last guess.
export function envCandidates(cwd, cockpitDir, row) {
  const out = [];
  for (let d = cwd || "", n = 0; d && d !== "/" && n < 12; d = d.slice(0, d.lastIndexOf("/")), n++) out.push(d);
  out.push(workdirOf(cockpitDir, row));
  return [...new Set(out)].map((dir) => ({ dir, env: `${dir}/.hw/${row.run}/env` }));
}

// A project or task is a folder name: never a path.
const SAFE = /^(?!\.+$)[\w.-]+$/;

// The live rows of one state file's text, in hw's order; [] for a dead, unreadable or foreign file.
export function rowsOf(text, now) {
  let s;
  try { s = JSON.parse(text); } catch { return []; }
  if (!s || s.schema !== 1 || !Array.isArray(s.rows) || s.herdr?.ok === false) return [];
  if (!(now - s.generated_at <= FRESH_MS)) return [];
  return s.rows.filter((r) => r && SAFE.test(r.project) && SAFE.test(r.task) && typeof r.run === "string"
    && typeof r.pane === "string" && r.attention !== "gone")
    .map((r) => ({ id: r.id, project: r.project, task: r.task, run: r.run, pane: r.pane, attention: r.attention }));
}

// One row's costs and ports: its pane's tree plus the trees of the processes listening on its ports.
export function measure(ports, rootPids, listeners, tables, claimed) {
  const cells = ports.map((p) => ({ ...p, live: listeners.has(p.port) }));
  const roots = [...rootPids, ...ports.map((p) => listeners.get(p.port)?.pid)];
  return { ports: cells, ...sumTrees(roots, tables, claimed) };
}

// The machine strip: each figure, its cap and whether it is over. Executors count the live rows.
export function machine({ load1, memory, executors }) {
  return {
    executors: { value: executors, cap: CAP.executors, over: executors >= CAP.executors },
    load: { value: load1, cap: CAP.load1, over: load1 !== null && load1 > CAP.load1 },
    memory,
  };
}

export const bytes = (kib) => {
  const b = kib * 1024;
  return b >= 1 << 30 ? `${(b / (1 << 30)).toFixed(1)}G` : `${Math.round(b / (1 << 20))}M`;
};
export const bytesOf = (n) => bytes(n / 1024);
export const percent = (cpu) => `${Math.round(cpu)}%`;
