import type { components } from "@garam/platform-sdk-ts/api";

type CoworkPage = components["schemas"]["CoworkPage"];

/** A page as garam answers one, with `over` for what a test is about. */
export function coworkPage(
  over: Partial<CoworkPage> & { id: string; title: string },
): CoworkPage {
  return {
    position: "a",
    kind: "page",
    properties: {},
    sheet: { properties: [], views: [] },
    access: { role: "manage", own: true },
    author: "grn:root/iam/user/alice",
    editor: "grn:root/iam/user/alice",
    version: 1,
    size: 0,
    createdAt: "2026-01-02T03:04:05Z",
    changedAt: "2026-01-02T03:04:05Z",
    ...over,
  };
}
