// Drag-to-reorder of the Spaces list, as a reducer: plain node runs it (reorder.test.mjs), main.js only wires pointer events to it.
//
// state = { pressed: spaceId | null, over: spaceId | null }. Every function returns the next state (the SAME object when nothing
// changed, so a caller can skip a repaint) and, for `release`, the one action to run: a `space.move` or a `space.select`.

export const IDLE = Object.freeze({ pressed: null, over: null });

// A press on a row starts a gesture that is a click until the pointer is over another row.
export const press = (_s, id) => ({ pressed: id, over: id });

// The pointer is over `id`. `ok` is false for a row the dragged space cannot go to (another machine): no target then.
export function enter(s, id, ok) {
  if (s.pressed === null) return s;
  const over = ok ? id : null;
  return s.over === over ? s : { pressed: s.pressed, over };
}

// The pointer left the list: the drag is cancelled (a release outside reaches nobody).
export const leave = (s) => (s.pressed === null && s.over === null ? s : IDLE);

// A release, on row `id` (a row's own mouse-up: that row IS the target, whatever the pointer reported before) or on the list (`id` null:
// the last row the pointer was over). `list`: the spaces in their current order, each `{ id, machine }`. space.move's index is 1-based,
// as the app's own mod sends it.
export function release(s, id, list) {
  if (s.pressed === null) return { state: s, action: null };
  const target = id ?? s.over;
  const at = target === null ? -1 : list.findIndex((x) => x.id === target);
  if (at !== -1 && target !== s.pressed && sameMachine(list, s.pressed, target)) {
    return { state: IDLE, action: { run: "space.move", args: { id: s.pressed, index: at + 1 } } };
  }
  if (id !== null && id === s.pressed) return { state: IDLE, action: { run: "space.select", args: { id } } };
  return { state: IDLE, action: null };
}

// Whether `a` may be dragged to `b`: only within one machine (a space's machine is null for this computer).
export function sameMachine(spaces, a, b) {
  const m = (id) => spaces.find((s) => s.id === id);
  const x = m(a), y = m(b);
  return x !== undefined && y !== undefined && (x.machine ?? null) === (y.machine ?? null);
}
