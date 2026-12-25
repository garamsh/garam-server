import type { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import type { usePort } from "./ports";
import { notify, notifyFailure } from "./toasts";

/**
 * Moves a page to the trash and says so, with the way back. A reader
 * who was on one of them is taken to the parent, or to Cowork's home,
 * and back again by the way back.
 */
export async function trashPage({
  port,
  org,
  t,
  router,
  id,
  name,
  parent,
  open,
}: {
  port: ReturnType<typeof usePort>;
  org: string;
  t: ReturnType<typeof useTranslator>;
  router: { push: (href: string) => void };
  id: string;
  name: string;
  parent: string | null;
  /** The open page, where it goes with this one. */
  open?: string;
}) {
  const said = (error: unknown) =>
    notifyFailure(error instanceof Error ? error.message : String(error));
  try {
    await port.trashPage(id);
  } catch (error) {
    said(error);
    return;
  }
  // What is inside goes too. The tree holds no files, so no count of it
  // is given.
  notify(
    t("cowork.trashed", { name }),
    {
      label: t("cowork.w.undo"),
      undoFailed: t("undo.notUndone"),
      run: () =>
        port.restorePage(id).then(() => {
          if (open) router.push(coworkHref(org, open));
        }),
    },
    org,
  );
  if (open) router.push(coworkHref(org, parent ?? undefined));
}
