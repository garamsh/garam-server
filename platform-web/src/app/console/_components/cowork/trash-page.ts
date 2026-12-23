import type { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import type { usePort } from "./ports";
import { notify } from "./toasts";

/**
 * Moves a page to the trash and says so, with the way back and with how
 * many pages under it went too. A reader who was on one of them is taken
 * to the parent, or to Cowork's home, and back again by the way back.
 */
export async function trashPage({
  port,
  org,
  t,
  router,
  id,
  name,
  parent,
  under,
  open,
  done,
}: {
  port: ReturnType<typeof usePort>;
  org: string;
  t: ReturnType<typeof useTranslator>;
  router: { push: (href: string) => void };
  id: string;
  name: string;
  parent: string | null;
  under: number;
  /** The open page, where it goes with this one. */
  open?: string;
  /** What is read again after the move, and after the way back. */
  done?: () => void;
}) {
  const said = (error: unknown) =>
    notify(error instanceof Error ? error.message : String(error));
  try {
    await port.trashPage(id);
  } catch (error) {
    said(error);
    return;
  }
  done?.();
  notify(
    under > 1
      ? t("cowork.trashedWith", { name, count: under })
      : under === 1
        ? t("cowork.trashedWithOne", { name })
        : t("cowork.trashed", { name }),
    {
      label: t("cowork.w.undo"),
      run: () =>
        void port.restorePage(id).then(() => {
          done?.();
          if (open) router.push(coworkHref(org, open));
        }, said),
    },
  );
  if (open) router.push(coworkHref(org, parent ?? undefined));
}
