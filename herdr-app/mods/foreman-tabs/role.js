// Who a terminal is, read from what hw and bin/brain put on it — never from a title.
//   executor: carries the label `hw_task` (with `hw_run` and `hw_project`), set by `hw`, and no `hw_role`:
//             a lane's dev server carries the task's labels plus an `hw_role` (bin/cockpit-state:296 draws the same line).
//   brainer:  named `brain-<lane>` and carries no `hw_task`.
//   other:    anything else keeps the app's own program icon.
// Imports nothing from the app, so role.test.mjs runs it under plain node.

export const ROLE_ICON = {
  brainer: "mods/foreman-agents/brain.svg",
  executor: "mods/foreman-agents/hard-hat.svg",
};

const BRAINER = /^brain-\S+$/;

export function roleOf(terminal) {
  if (terminal?.labels?.hw_task && !terminal.labels.hw_role) return "executor";
  if (BRAINER.test(terminal?.name ?? "")) return "brainer";
  return "other";
}

// The role's icon path, or null: the row then draws the program's own icon.
export const roleIcon = (terminal) => ROLE_ICON[roleOf(terminal)] ?? null;
