import { modelLabel, valid } from "./label.js";


// Executor models come from the cockpit, but an address can be reused before its next beat.
// Join the verified model against the live terminal's dispatch labels, never the address alone.
export function modelFor(published, terminal, now) {
  if (terminal?.state !== "live") return null;
  const labels = terminal.labels;
  const model = published?.[terminal.address];
  return labels?.hw_run && model?.run === labels.hw_run && model.project === labels.hw_project &&
    model.task === labels.hw_task && now <= model.until && valid(model.id) ? model.id : null;
}

// The current Pi extension and Claude statusline each publish on their own terminal, not via the accounts' usage files.
export function brainerModel(agent, terminal, verifiedSession) {
  if (terminal?.state !== "live") return null;
  const labels = terminal.labels;
  if (agent.app === "pi") {
    const id = labels?.hw_brainer_model;
    return valid(id) && id.includes("/") ? id : null;
  }
  const id = labels?.hw_claude_brainer_model;
  return agent.app === "claude-code" && valid(id) && verifiedSession &&
    labels.hw_claude_brainer_session === verifiedSession ? id : null;
}

function sessionBinding(raw) {
  try {
    const [sid, file] = JSON.parse(raw);
    const path = typeof file === "string" && /^(\/[^\0]+)\/(\d+)\.json$/.exec(file);
    if (path && path[1].endsWith("/sessions") && typeof sid === "string" &&
      /^[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12}$/i.test(sid)) return { sid, file, dir: path[1], pid: path[2] };
  } catch {}
  return null;
}

// A label is evidence of a measurement, not evidence that the session is still current.
// Watch Claude's own PID record, not statusline callbacks (which can be nested or late).
export class ClaudeSessions {
  constructor({ hc, readTextFile, watchFolder }) {
    this.hc = hc;
    this.read = readTextFile;
    this.watch = watchFolder;
    this.entries = new Map();
  }

  sync(terminals, cx) {
    for (const [addr, entry] of this.entries) {
      const terminal = terminals.get(addr);
      if (!terminal || terminal.labels?.hw_claude_brainer_session !== entry.raw ||
        (terminal.pid != null && String(terminal.pid) !== entry.binding.pid)) {
        this.entries.delete(addr);
        entry.watch?.cancel?.();
      }
    }
    for (const [addr, terminal] of terminals) {
      if (this.entries.has(addr)) continue;
      const raw = terminal.labels?.hw_claude_brainer_session;
      const binding = /^t[0-9a-z]+$/.test(addr) && sessionBinding(raw);
      if (!binding || (terminal.pid != null && String(terminal.pid) !== binding.pid)) continue;
      const entry = { raw, binding, current: false, epoch: 0, checking: null, watching: false };
      this.entries.set(addr, entry);
      this.start(addr, entry, cx);
    }
  }

  verified(addr) {
    const entry = this.entries.get(addr);
    return entry?.current ? entry.raw : null;
  }

  // The sidebar already refreshes its ages. On that beat, retry failed watches and
  // check live PIDs even when the terminal list omits them and no file has changed.
  refresh(cx) {
    for (const [addr, entry] of this.entries) {
      if (entry.watching) cx.spawn((cx) => this.verify(addr, entry, cx));
      else this.start(addr, entry, cx);
    }
  }

  start(addr, entry, cx) {
    entry.watching = true;
    cx.spawn((cx) => this.follow(addr, entry, cx));
  }

  show(entry, current, cx) {
    if (entry.current !== current) {
      entry.current = current;
      cx.notify();
    }
  }

  // One check per invalidation epoch. Only the watch advances the epoch; a refresh that finds
  // this epoch's check in flight joins it, so a slow read is never superseded by the next beat.
  async verify(addr, entry, cx) {
    const { epoch } = entry;
    if (entry.checking === epoch) return;
    entry.checking = epoch;
    const current = await this.matches(addr, entry.raw, entry.binding);
    if (this.entries.get(addr) !== entry || epoch !== entry.epoch) return;
    entry.checking = null;
    this.show(entry, current, cx);
  }

  async follow(addr, entry, cx) {
    const { dir, file } = entry.binding;
    const active = () => this.entries.get(addr) === entry;
    try {
      let recheck = true;
      while (active()) {
        const watch = entry.watch = this.watch(dir);
        if (recheck) void this.verify(addr, entry, cx);
        const paths = await watch;
        if (!active()) return;
        if (!paths.length) break; // canceled/reclaimed; the existing refresh can re-arm
        // The host returns absolute paths; the root in a batch means refresh all.
        recheck = paths.includes(file) || paths.includes(dir);
        if (recheck) {
          entry.epoch++; // revoke both the shown proof and any pending read
          this.show(entry, false, cx);
        }
      }
    } catch { /* failed watch: fail closed and retry on refresh, not in a spin */ }
    if (active()) {
      entry.watching = false;
      entry.epoch++;
      this.show(entry, false, cx);
    }
  }

  // The record's changes arrive as watch events, the terminal's PID does not: ask for it last,
  // so nothing is awaited between the identity answer and the badge.
  async matches(addr, raw, { sid, file, pid }) {
    try {
      if (JSON.parse(await this.read(file))?.sessionId !== sid) return false;
      const r = await this.hc(["get", addr, "--json"]);
      const terminal = r?.code === 0 ? JSON.parse(r.stdout) : null;
      return terminal?.address === addr && terminal.state === "live" && String(terminal.pid) === pid &&
        terminal.labels?.label === "brain" && !terminal.labels.hw_task && terminal.labels.hw_claude_brainer_session === raw;
    } catch { return false; }
  }
}
