import type { Page } from "@garam/design/cowork/port/model.ts";

// A page with an assignee is a task (ADR-0377), which the tree and the
// search for a page leave out, with all under it.
export function withoutTasks(
  pages: Record<string, Page>,
): Record<string, Page> {
  const ofTask = (page: Page | undefined): boolean =>
    !!page && (!!page.values.assignee || ofTask(pages[page.parent ?? ""]));
  return Object.fromEntries(
    Object.entries(pages).filter(([, page]) => !ofTask(page)),
  );
}
