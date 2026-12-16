// Load with pi -e, or call this factory from an existing Pi adapter.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { truncateToWidth, visibleWidth, wrapTextWithAnsi } from "@earendil-works/pi-tui";
import { homedir } from "node:os";
import { relative, isAbsolute, sep } from "node:path";

const count = (n: number) => n < 1000 ? `${Math.round(n)}` : n < 1_000_000 ? `${+(n / 1000).toFixed(1)}k` : `${+(n / 1_000_000).toFixed(1)}M`;

export default function readableFooter(pi: ExtensionAPI) {
  let current: import("@earendil-works/pi-coding-agent").ExtensionContext;
  pi.on("model_select", (_event, ctx) => { current = ctx; });
  pi.on("session_start", (_event, ctx) => {
    current = ctx;
    if (!ctx.hasUI) return;
    ctx.ui.setFooter((tui, theme, data) => {
      const unsubscribe = data.onBranchChange(() => tui.requestRender());
      return {
        dispose: unsubscribe,
        invalidate() {},
        render(width: number) {
          if (width <= 0) return [];
          const usage = current.getContextUsage();
          const limit = usage?.contextWindow ?? current.model?.contextWindow;
          const tokens = usage?.tokens;
          const known = tokens != null && Number.isFinite(tokens) && limit != null && limit > 0;
          const percent = known ? Math.max(0, Math.min(100, tokens / limit * 100)) : 0;
          const filled = Math.round(percent / 10);
          const bar = known ? "●".repeat(filled) + "○".repeat(10 - filled) : "??????????";
          const context = `${bar} ${known ? count(tokens) : "?"}/${limit ? count(limit) : "?"}`;
          const contextColor = percent > 90 ? "error" : percent > 70 ? "warning" : "text";
          const model = theme.bold(theme.fg("text", current.model?.id || "no-model"));
          const thinking = theme.fg("muted", `thinking ${pi.getThinkingLevel()}`);
          const cwd = ctx.cwd;
          const rel = relative(homedir(), cwd);
          const path = rel === "" ? "~" : !rel.startsWith(`..${sep}`) && rel !== ".." && !isAbsolute(rel) ? `~${sep}${rel}` : cwd;
          const branch = data.getGitBranch();
          const location = theme.fg("muted", path) + (branch ? ` ${theme.fg("accent", `(${branch})`)}` : "");
          const experimental = process.env.PI_EXPERIMENTAL === "1" ? ` ${theme.bold(theme.fg("warning", "xp"))}` : "";
          const heading = model + "  " + thinking;
          const lines = [
            ...(visibleWidth(heading) <= width ? [heading] : [model, thinking]),
            ...wrapTextWithAnsi(theme.fg(contextColor, context) + experimental, width),
            ...wrapTextWithAnsi(location, width),
          ];
          for (const [, status] of [...data.getExtensionStatuses()].sort(([a], [b]) => a.localeCompare(b))) {
            const clean = status.replace(/[\r\n\t]/g, " ").replace(/ +/g, " ").trim();
            if (clean) lines.push(...wrapTextWithAnsi(clean, width));
          }
          return lines.map(line => truncateToWidth(line, width));
        },
      };
    });
  });
}
