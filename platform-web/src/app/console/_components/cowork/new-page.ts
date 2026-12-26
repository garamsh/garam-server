"use client";

import { readTree } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import { usePort } from "./ports";
import type { ShellCowork } from "./report";
import { notifyFailure } from "./toasts";

/**
 * Makes a page or a folder at the foot of the top pages and goes to it.
 * `shell` is absent until the console reports Cowork's, and nothing is
 * made before then.
 */
export function useNewPage(
  org: string,
  shell: ShellCowork | undefined,
  go: (href: string) => void,
): (folder?: boolean) => Promise<void> {
  const t = useTranslator();
  const port = usePort(shell?.people.find((p) => p.you)?.id ?? "", org);
  return async (folder = false) => {
    if (shell === undefined) return;
    const last = Object.values(readTree(shell.tree, shell.timeZone))
      .filter((p) => p.parent === null)
      .sort((a, b) => a.order - b.order)
      .at(-1);
    try {
      const made = await port.createPage(null, last?.id, { folder });
      go(coworkHref(org, made.id));
    } catch (error) {
      // A server that knows no folders leaves a page behind, and is said so.
      const lost =
        (error as { code?: string }).code === "cowork.folder_unknown";
      notifyFailure(
        lost
          ? t("cowork.pageNoFolder")
          : error instanceof Error
            ? error.message
            : String(error),
      );
    }
  };
}

// The organization a new folder was asked of from outside Cowork, whose
// pages are read once its screen is shown.
let folderAsked: string | null = null;

/** Asks Cowork's screen to make a folder as it opens. */
export function askNewFolder(org: string): void {
  folderAsked = org;
}

/** Whether a folder was asked of this organization, which is then taken. */
export function takeNewFolder(org: string): boolean {
  const asked = folderAsked === org;
  if (asked) folderAsked = null;
  return asked;
}

/** Forgets a request no Cowork screen could be read to answer. */
export function dropNewFolder(): void {
  folderAsked = null;
}
