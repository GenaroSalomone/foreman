// Prose-first TUI, adapted from the personal setup brainer pilot. Rendering only:
// Pi still owns tool execution, stored results, and its click / expand controls.
import { ToolExecutionComponent, type ExtensionAPI, type ToolRenderers } from "@earendil-works/pi-coding-agent";
import { Box, Container, getCapabilities, getImageDimensions, imageFallback, replaceControlCharacters, stripTerminalSequences, Text, TruncatedText, truncateToWidth, visibleWidth } from "@earendil-works/pi-tui";

const ROUTINE = ["hw-ledger", "hw-turn-end", "hw-turn-close", "hw-turn-wake"];
const MARK = "⏺ ";
const cleanLine = (text: string) => replaceControlCharacters(stripTerminalSequences(text)).trim();
const firstLine = (text: string) => cleanLine(text.trimStart().split(/\r?\n/, 1)[0]);

function argumentSummary(args: Record<string, unknown> = {}): string {
  // Show useful labels, paths or commands, not tool payloads such as a whole file or a patch.
  for (const key of ["command", "path", "pattern", "query", "label", "name", "id"]) {
    const value = args?.[key];
    if (typeof value === "string" && value.trim()) return cleanLine(value);
  }
  return cleanLine(Object.keys(args ?? {}).join(", "));
}

// Pi's missing-slot fallbacks are internal. Supply their equivalent for expanded generic tools.
function genericRenderers(name: string): Required<Pick<ToolRenderers, "renderCall" | "renderResult">> {
  return {
    renderCall(args, theme) {
      const title = theme.fg("toolTitle", theme.bold(name));
      const detail = Object.entries(args ?? {}).map(([key, value]) =>
        `\n  ${key}: ${typeof value === "string" ? value : JSON.stringify(value)}`).join("");
      return new Text(title + theme.fg("muted", stripTerminalSequences(detail).split("\n").map(replaceControlCharacters).join("\n")), 0, 0);
    },
    renderResult(result, _options, theme, { showImages }) {
      const showInlineImages = showImages && getCapabilities().images;
      const output = result.content.flatMap(part => {
        if (part.type === "text") return stripTerminalSequences(part.text).replaceAll("\r", "").split("\n").map(replaceControlCharacters);
        if (part.type === "image" && !showInlineImages) {
          return imageFallback(part.mimeType, getImageDimensions(part.data, part.mimeType) ?? undefined);
        }
        return [];
      }).join("\n");
      return output ? new Text(theme.fg("toolOutput", output), 0, 0) : new Container();
    },
  };
}

// Pi 1.10 appends native images after the result renderer, even for an empty self shell.
// Gate only this renderer's rows at that boundary; leave Pi's image creation, settings,
// click/Ctrl+O, and result data intact. Symbols survive extension reloads without stacking wrappers.
const COMPACT_CALL = Symbol.for("hw.pi.compact-tool-call");
const IMAGE_GATE = Symbol.for("hw.pi.compact-image-gate");
function gateNativeImages() {
  type ImageBoundary = {
    updateDisplay(): void;
    expanded: boolean;
    showImages: boolean;
    toolDefinition?: { renderCall?: { [COMPACT_CALL]?: boolean } };
    [IMAGE_GATE]?: boolean;
  };
  const prototype = ToolExecutionComponent.prototype as unknown as ImageBoundary;
  if (prototype[IMAGE_GATE]) return;
  const update = prototype.updateDisplay;
  if (typeof update !== "function") throw new Error("Pi changed its native tool image rendering boundary");
  prototype.updateDisplay = function () {
    if (this.expanded || !this.showImages || !this.toolDefinition?.renderCall?.[COMPACT_CALL]) return update.call(this);
    const showImages = this.showImages;
    this.showImages = false;
    try { return update.call(this); } finally { this.showImages = showImages; }
  };
  prototype[IMAGE_GATE] = true;
}

export default function (pi: ExtensionAPI) {
  gateNativeImages();
  pi.registerToolRenderer((name, next) => {
    const base = next();
    const generic = genericRenderers(name);
    const { renderCall = generic.renderCall, renderResult = generic.renderResult } = base ?? {};
    // No padded background in the compact view. Expanded native renderers get their background back.
    const whole = (component: ReturnType<typeof renderCall>, context: Parameters<typeof renderCall>[2], theme: Parameters<typeof renderCall>[1]) => {
      if (base?.renderShell === "self") return component;
      const box = new Box(context.outputPad, 0, text => theme.bg(context.isError ? "toolErrorBg" : context.isPartial ? "toolPendingBg" : "toolSuccessBg", text));
      box.addChild(component);
      return box;
    };
    return {
      ...base,
      renderShell: "self",
      renderCall: Object.assign<NonNullable<ToolRenderers["renderCall"]>, { [COMPACT_CALL]: true }>((args, theme, context) => {
        if (context.expanded) {
          return whole(renderCall(args, theme, { ...context, lastComponent: undefined }), context, theme);
        }
        // The error row belongs to renderResult so that its actual diagnostic is available.
        if (context.isError) return new Container();
        const label = `${MARK}${context.isPartial ? "…" : "ok"} ${cleanLine(name)}`;
        const summary = argumentSummary(args);
        return new TruncatedText(theme.fg("muted", label + (summary ? ` · ${summary}` : "")), context.outputPad, 0);
      }, { [COMPACT_CALL]: true }),
      renderResult(result, options, theme, context) {
        if (options.expanded) {
          return whole(renderResult(result, options, theme, { ...context, lastComponent: undefined }), context, theme);
        }
        if (!context.isError) return new Container();
        const preview = result.content.map(part => part.type === "text" ? firstLine(part.text) : "").find(Boolean);
        const summary = argumentSummary(context.args);
        const detail = [preview, summary].filter(Boolean).join(" · ");
        const prefix = `${MARK}err `;
        const pad = context.outputPad;
        return {
          invalidate() {},
          render(width: number) {
            // Reserve cells for the diagnostic and, if arguments follow it, the final ellipsis.
            const diagnosticWidth = Math.min(12, preview ? visibleWidth(preview) + (summary ? 3 : 0) : visibleWidth(detail));
            const nameWidth = width - 2 * pad - visibleWidth(prefix + " · ") - diagnosticWidth;
            const label = detail ? truncateToWidth(cleanLine(name), Math.max(0, nameWidth), "…") : cleanLine(name);
            const line = prefix + label + (detail ? (label ? " · " : "") + detail : "");
            return new TruncatedText(theme.fg("error", line), pad, 0).render(width);
          },
        };
      },
    };
  });

  for (const type of ROUTINE) {
    pi.registerMessageRenderer(type, (message, options, theme) => {
      if (options.expanded) return undefined; // use Pi's full rendering
      const content = typeof message.content === "string" ? message.content
        : message.content.map(part => part.type === "text" ? part.text : "").join(" ");
      const preview = firstLine(content);
      return new TruncatedText(theme.fg("muted", `${MARK}${type}${preview ? ` · ${preview}` : ""}`), options.outputPad, 0);
    });
  }
}
