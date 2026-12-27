import type { DraftStore, Keeping } from "@garam/design/cowork/port/port.ts";

// Longer than the screens take to hand an edit to their store.
const NOTED_MS = 600;

/**
 * `store`, remembering what became of each record it was handed, so a
 * tab about to load anew knows whether the load brings its writing back.
 */
export function watchDrafts(store: DraftStore) {
  const records = new Map<string, { keeping?: Keeping; words: string }>();
  const drafts: DraftStore = {
    ...store,
    keep: async (writing) => {
      const { title, runs } = writing.draft;
      const record = {
        keeping: undefined as Keeping | undefined,
        words: [title?.text, ...runs.flatMap((run) => run.lines)]
          .filter(Boolean)
          .join("\n"),
      };
      records.set(writing.id, record);
      return (record.keeping = await store.keep(writing));
    },
    drop: async (id) => {
      records.delete(id);
      await store.drop(id);
    },
  };
  return {
    drafts,
    /** Whether every edit of a screen that holds some is kept. */
    async allKept() {
      await new Promise((done) => setTimeout(done, NOTED_MS));
      const all = [...records.values()];
      return all.length > 0 && all.every((one) => one.keeping === "kept");
    },
    words: () => [...records.values()].map((one) => one.words).join("\n\n"),
  };
}
