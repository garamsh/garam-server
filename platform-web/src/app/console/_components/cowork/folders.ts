import type { WirePage } from "@/features/orgs/actions";

/**
 * A page that may be marked a folder: a page of that kind, not a file, a
 * room or a canvas, and no to-do or schedule (ADR-0410).
 */
export const mayBeFolder = (page: WirePage) =>
  page.kind === "page" &&
  !["assignee", "status", "accountable", "when"].some(
    (id) => id in (page.properties ?? {}),
  );

/**
 * Runs a write about a folder. A server that knows no folders leaves a
 * page behind, and `refused` is told so.
 */
export async function folderWrite(
  work: () => Promise<unknown>,
  refused: () => void,
): Promise<void> {
  try {
    await work();
  } catch (error) {
    if ((error as { code?: string }).code !== "cowork.folder_unknown") {
      throw error;
    }
    refused();
  }
}
