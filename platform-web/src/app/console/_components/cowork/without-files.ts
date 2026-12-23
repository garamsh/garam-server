import type { Page } from "@garam/design/cowork/port/model.ts";

// The pages that are neither a file under a page nor under one, which
// the tree and the choice of a page to link leave out (ADR-0388 decision
// 4). A file at the top stays.
export function withoutFiles(
  pages: Record<string, Page>,
): Record<string, Page> {
  const inFile = (page: Page | undefined): boolean =>
    !!page &&
    ((!!page.file && !!page.parent) || inFile(pages[page.parent ?? ""]));
  return Object.fromEntries(
    Object.entries(pages).filter(([, page]) => !inFile(page)),
  );
}
