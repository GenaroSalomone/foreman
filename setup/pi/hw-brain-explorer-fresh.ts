// Loaded only by the registered setup brain-explorer. Direct and data-only
// group calls are normalized before launch in hw-brainer.ts; an opaque workflow
// or an operator command can choose its own child context. Reject those forks
// before Pi submits the child's task (including a retained fork on resume).
import { basename, dirname, join } from "node:path";

export default function (pi: any) {
  pi.on("input", (_event: any, ctx: any) => {
    const session = ctx.sessionManager;
    const header = session.getHeader();
    if (!header?.parentSession) return;
    // Fresh sessions also have a parent link for lineage. The plugin stores forks
    // beneath the parent's `forks` directory and replays messages older than the header.
    const file = session.getSessionFile();
    const forks = join(dirname(header.parentSession), basename(header.parentSession, ".jsonl"), "forks");
    const started = Date.parse(header.timestamp);
    const inherited = !Number.isFinite(started) || session.buildSessionProjection().messages.some(
      (message: any) => typeof message.timestamp === "number" && message.timestamp < started);
    if ((!file || dirname(file) !== forks) && !inherited) return;
    ctx.ui?.notify?.("brain-explorer requires fresh context; no task was submitted to this fork.", "warning");
    return { action: "handled" };
  });
}
