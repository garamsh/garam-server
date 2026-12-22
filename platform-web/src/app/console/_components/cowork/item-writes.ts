import type { Value } from "@garam/design/cowork/port/model.ts";

import type { WebCoworkPort } from "@/features/orgs/actions";

/**
 * The writes to the pages listed inside the one open: one at a time to
 * each, in the order made, each over the version the one before it
 * answered, so a person's own typing never refuses itself.
 */
export function createItemWrites(port: WebCoworkPort) {
  const tails = new Map<string, Promise<unknown>>();
  // The title typed and not yet kept.
  const titles = new Map<string, { title: string; kept: Promise<void> }>();

  function after<T>(id: string, work: () => Promise<T>): Promise<T> {
    const next = (tails.get(id) ?? Promise.resolve()).then(work);
    tails.set(
      id,
      next.catch(() => {}),
    );
    return next;
  }

  return {
    pendingTitle: (id: string) => titles.get(id)?.title,

    /** What is typed while a title waits its turn takes its place. */
    title(id: string, title: string, version: number): Promise<void> {
      const waiting = titles.get(id);
      if (waiting) {
        waiting.title = title;
        return waiting.kept;
      }
      const next = { title, kept: Promise.resolve() };
      titles.set(id, next);
      next.kept = after(id, async () => {
        // Typing from here on queues the write after this one.
        titles.delete(id);
        await port.changePage(
          id,
          { title: next.title },
          port.wire(id)?.version ?? version,
        );
      });
      return next.kept;
    },

    values: (id: string, values: Record<string, Value | null>) =>
      after(id, () => port.setPageValues(id, values)),
  };
}
