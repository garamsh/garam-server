/** Runs `then` once what is written on the open page is kept. */
type Leave = (then: () => void) => unknown;

let shown: { id: string; leave: Leave } | undefined;

/**
 * Says which page is on screen, for what acts on it from outside, as a
 * row of the tree does. Answers what takes it back.
 */
export function holdOpenPage(id: string, leave: Leave): () => void {
  const held = { id, leave };
  shown = held;
  return () => {
    if (shown === held) shown = undefined;
  };
}

/** Runs `then` at once, or after the open page's words where it is `id`. */
export function afterKept(id: string, then: () => void): void {
  if (shown?.id === id) void shown.leave(then);
  else then();
}
