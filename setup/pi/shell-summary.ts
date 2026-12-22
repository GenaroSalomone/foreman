// Standalone: pi -e /absolute/path/to/setup/pi/shell-summary.ts
// To auto-load in standalone Pi, link this file into the agent's extensions directory.
// For hw launches with -ne, append that explicit -e alongside -e .../hw-executor.ts;
// discovery is off, and the adapter must still load. Use instead of compact-bash.ts.
import type { ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { Container, Text } from "@earendil-works/pi-tui";

export default function (pi: ExtensionAPI) {
  pi.registerToolRenderer((name, next) => {
    const base = next();
    // A downstream renderer that owns its shell already owns both collapsed and expanded views.
    if (name !== "bash" || base?.renderShell === "self" || !base?.renderCall || !base.renderResult) return base;
    const { renderCall, renderResult } = base;

    // The renderer owns one tool row, not its neighbors. One completed row = one call.
    return {
      ...base,
      renderCall(args, theme, context) {
        if (context.expanded || context.isError) {
          // The previous component may be ours, not the native renderer's type.
          return renderCall(args, theme, { ...context, lastComponent: undefined });
        }
        const label = !context.isPartial ? "Ran 1 shell command"
          : context.executionStarted ? "Running shell command…" : "Preparing shell command…";
        return new Text(theme.fg("muted", label), 0, 0);
      },
      renderResult(result, options, theme, context) {
        if (options.expanded || context.isError) {
          return renderResult(result, options, theme, { ...context, lastComponent: undefined });
        }
        return new Container();
      },
    };
  });
}
