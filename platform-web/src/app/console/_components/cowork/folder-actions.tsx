"use client";

import { folderCommands } from "@garam/design/cowork/palette/folder-commands.ts";
import { canEdit } from "@garam/design/cowork/tree/tree.ts";
import { usePathname, useRouter } from "next/navigation";

import { readTree, type WirePage } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { parseConsolePath } from "../navigation";
import { usePageAction } from "../page-actions";
import { folderWrite, mayBeFolder } from "./folders";
import { coworkHref } from "./links";
import { usePort } from "./ports";
import { notifyFailure } from "./toasts";

/**
 * Lists the folder commands in the command palette while the Cowork
 * route is on screen (ADR-0388 decision 3): a new folder, and the mark
 * of the open page where the person may change it.
 */
export function FolderActions({
  org,
  user,
  tree,
  mayWrite,
  after,
}: {
  org: string;
  user: string;
  /** Every page of the tree, without bodies. */
  tree: WirePage[];
  mayWrite: boolean;
  /** The page a new one at the top goes after. */
  after?: string;
}) {
  const t = useTranslator();
  const router = useRouter();
  const location = parseConsolePath(usePathname());
  const port = usePort(user, org);
  const open = location.kind === "org" ? location.item : undefined;
  const wire = tree.find((page) => page.id === open);
  const marked =
    wire &&
    canEdit(wire.access.role) &&
    (wire.sheet.folder || mayBeFolder(wire))
      ? readTree([wire], "UTC")[wire.id]
      : null;

  const run = (work: () => Promise<unknown>, refusal: string) =>
    void folderWrite(work, () => notifyFailure(refusal)).catch(
      (error: unknown) =>
        notifyFailure(error instanceof Error ? error.message : String(error)),
    );
  const [make, mark] = folderCommands(
    (word) => t(`cowork.w.${word}`),
    marked ?? null,
    {
      newFolder: () =>
        run(async () => {
          const made = await port.createPage(null, after, { folder: true });
          router.push(coworkHref(org, made.id));
        }, t("cowork.pageNoFolder")),
      setFolder: (id, on) =>
        run(() => port.setFolder!(id, on), t("cowork.noFolders")),
    },
  );
  usePageAction(mayWrite ? { label: make.label } : undefined, make.run);
  usePageAction(mark && { label: mark.label }, () => mark?.run());
  return null;
}
