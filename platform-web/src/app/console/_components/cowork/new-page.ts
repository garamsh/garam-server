"use client";

import { readTree } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import { usePort } from "./ports";
import type { ShellCowork } from "./report";
import { notifyFailure } from "./toasts";

/**
 * Makes a page or a drawer at the foot of the top pages and goes to it.
 * `shell` is absent until the console reports Cowork's, and nothing is
 * made before then.
 */
export function useNewPage(
  org: string,
  shell: ShellCowork | undefined,
  go: (href: string) => void,
): (drawer?: boolean) => Promise<void> {
  const t = useTranslator();
  const port = usePort(shell?.people.find((p) => p.you)?.id ?? "", org);
  return async (drawer = false) => {
    if (shell === undefined) return;
    const last = Object.values(readTree(shell.tree, shell.timeZone))
      .filter((p) => p.parent === null)
      .sort((a, b) => a.order - b.order)
      .at(-1);
    try {
      const made = await port.createPage(null, last?.id, { drawer });
      go(coworkHref(org, made.id));
    } catch (error) {
      // A server that knows no drawers leaves a page behind, and is said so.
      const lost =
        (error as { code?: string }).code === "cowork.drawer_unknown";
      notifyFailure(
        lost
          ? t("cowork.pageNoDrawer")
          : error instanceof Error
            ? error.message
            : String(error),
      );
    }
  };
}
