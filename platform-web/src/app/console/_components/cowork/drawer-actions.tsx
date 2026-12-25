"use client";

import { drawerCommands } from "@garam/design/cowork/palette/drawer-commands.ts";
import { canEdit } from "@garam/design/cowork/tree/tree.ts";
import { usePathname, useRouter } from "next/navigation";

import { readTree, type WirePage } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { parseConsolePath } from "../navigation";
import { usePageAction } from "../page-actions";
import { drawerWrite, mayBeDrawer } from "./drawers";
import { coworkHref } from "./links";
import { usePort } from "./ports";
import { notifyFailure } from "./toasts";

/**
 * Lists the drawer commands in the command palette while the Cowork
 * route is on screen (ADR-0388 decision 3): a new drawer, and the mark
 * of the open page where the person may change it.
 */
export function DrawerActions({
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
    (wire.sheet.drawer || mayBeDrawer(wire))
      ? readTree([wire], "UTC")[wire.id]
      : null;

  const run = (work: () => Promise<unknown>, refusal: string) =>
    void drawerWrite(work, () => notifyFailure(refusal)).catch(
      (error: unknown) =>
        notifyFailure(error instanceof Error ? error.message : String(error)),
    );
  const [make, mark] = drawerCommands(
    (word) => t(`cowork.w.${word}`),
    marked ?? null,
    {
      newDrawer: () =>
        run(async () => {
          const made = await port.createPage(null, after, { drawer: true });
          router.push(coworkHref(org, made.id));
        }, t("cowork.pageNoDrawer")),
      setDrawer: (id, on) =>
        run(() => port.setDrawer!(id, on), t("cowork.noDrawers")),
    },
  );
  usePageAction(mayWrite ? { label: make.label } : undefined, make.run);
  usePageAction(mark && { label: mark.label }, () => mark?.run());
  return null;
}
