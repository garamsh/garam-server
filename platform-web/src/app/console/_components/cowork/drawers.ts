import type { WirePage } from "@/features/orgs/actions";

/**
 * A page that may be marked a drawer: a page of that kind, not a file, a
 * room or a canvas, and no to-do or schedule (ADR-0410).
 */
export const mayBeDrawer = (page: WirePage) =>
  page.kind === "page" &&
  !["assignee", "status", "accountable", "when"].some(
    (id) => id in (page.properties ?? {}),
  );

/**
 * Runs a write about a drawer. A server that knows no drawers leaves a
 * page behind, and `refused` is told so.
 */
export async function drawerWrite(
  work: () => Promise<unknown>,
  refused: () => void,
): Promise<void> {
  try {
    await work();
  } catch (error) {
    if ((error as { code?: string }).code !== "cowork.drawer_unknown") {
      throw error;
    }
    refused();
  }
}
