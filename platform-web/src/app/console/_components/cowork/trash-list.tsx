"use client";

import { useRouter } from "next/navigation";
import { useTransition } from "react";

import { LocalTime } from "@/components/local-time";
import type { CoworkPageKind } from "@/features/orgs";
import {
  purgeCoworkNode,
  restoreCoworkNode,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { useTranslator } from "@/lib/messages/locale-context";
import { isUnsent } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../action-dialog";
import { coworkHref } from "./links";
import { notify } from "./toasts";

/** A page in the trash, as its row says it. */
export type TrashRow = {
  id: string;
  kind: CoworkPageKind;
  title: string;
  /** Where it was trashed from, as words. */
  from: string;
  changedAt: string;
  canRestore: boolean;
  canPurge: boolean;
};

const idle: RegistrationState = { status: "idle" };
const done = (state: { status: string }) => state.status === "done";

/**
 * What is in the trash, each row with the acts the caller may do on its
 * page.
 */
export function TrashList({
  org,
  rows,
  locale,
}: {
  org: string;
  rows: readonly TrashRow[];
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <div className="overflow-x-auto rounded-xl border">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b bg-muted/50 text-left text-muted-foreground">
            <th className="px-4 py-2 font-medium">
              {t("cowork.column.title")}
            </th>
            <th className="px-4 py-2 font-medium">{t("cowork.column.type")}</th>
            <th className="px-4 py-2 font-medium">{t("cowork.column.from")}</th>
            <th className="px-4 py-2 font-medium">
              {t("cowork.column.changed")}
            </th>
            <th className="px-4 py-2" />
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={row.id} className="border-b last:border-b-0">
              <td className="px-4 py-3 font-medium">{row.title}</td>
              <td className="px-4 py-3">{t(`cowork.type.${row.kind}`)}</td>
              <td className="px-4 py-3">{row.from}</td>
              <td className="px-4 py-3">
                <LocalTime value={row.changedAt} locale={locale} />
              </td>
              <td className="px-4 py-3">
                <div className="flex justify-end gap-2">
                  {row.canRestore && <Restore org={org} row={row} />}
                  {row.canPurge && (
                    <ActionDialog
                      trigger={
                        <Button
                          size="sm"
                          variant="destructive"
                          disabled={!hydrated}
                        >
                          {t("cowork.purge")}
                        </Button>
                      }
                      title={t("cowork.purge")}
                      description={
                        <p>{t("cowork.purgeSaid", { name: row.title })}</p>
                      }
                      action={purgeCoworkNode}
                      initialState={idle}
                      fields={{ org, id: row.id }}
                      confirmLabel={t("cowork.purge")}
                      dismissLabel={t("cowork.dismiss")}
                      pendingLabel={t("cowork.pending")}
                      destructive
                      done={done}
                    />
                  )}
                </div>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Brings a page back at once, then says where it can be opened. */
function Restore({ org, row }: { org: string; row: TrashRow }) {
  const t = useTranslator();
  const router = useRouter();
  const hydrated = useHydrated();
  const [pending, start] = useTransition();
  const restore = () =>
    start(async () => {
      const fields = new FormData();
      fields.set("org", org);
      fields.set("id", row.id);
      try {
        const next = await restoreCoworkNode(idle, fields);
        if (next.status === "error") notify(next.message);
        else {
          notify(t("cowork.restored", { name: row.title }), {
            label: t("cowork.openRestored"),
            run: () => router.push(coworkHref(org, row.id)),
          });
        }
      } catch (error) {
        if (!isUnsent(error)) throw error;
        notify(t("shared.unsent"));
      }
    });
  return (
    <Button
      size="sm"
      variant="outline"
      disabled={!hydrated || pending}
      onClick={restore}
    >
      {t("cowork.w.restore")}
    </Button>
  );
}
