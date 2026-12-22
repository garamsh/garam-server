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
  const titles = new Map<string, string>();

  function after<T>(id: string, work: () => Promise<T>): Promise<T> {
    const next = (tails.get(id) ?? Promise.resolve()).then(work);
    tails.set(
      id,
      next.catch(() => {}),
    );
    return next;
  }

  return {
    pendingTitle: (id: string) => titles.get(id),

    /** What is typed while a title waits its turn takes its place. */
    title(id: string, title: string, version: number): Promise<void> {
      const waiting = titles.has(id);
      titles.set(id, title);
      if (waiting) return Promise.resolve();
      return after(id, async () => {
        // Typing from here on queues the write after this one.
        const sent = titles.get(id)!;
        titles.delete(id);
        await port.changePage(
          id,
          { title: sent },
          port.wire(id)?.version ?? version,
        );
      });
    },

    values: (id: string, values: Record<string, Value | null>) =>
      after(id, () => port.setPageValues(id, values)),
  };
}
