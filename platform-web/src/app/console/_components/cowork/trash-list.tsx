"use client";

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
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../action-dialog";

/** A page in the trash, as its row says it. */
export type TrashRow = {
  id: string;
  kind: CoworkPageKind;
  title: string;
  /** Where it was trashed from, as words. */
  from: string;
  changedAt: string;
};

const idle: RegistrationState = { status: "idle" };
const done = (state: { status: string }) => state.status === "done";

/**
 * What is in the trash, with Restore and Delete for good for a caller
 * who may write.
 */
export function TrashList({
  org,
  rows,
  mayWrite,
  locale,
}: {
  org: string;
  rows: readonly TrashRow[];
  mayWrite: boolean;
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
            {mayWrite && <th className="px-4 py-2" />}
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
              {mayWrite && (
                <td className="px-4 py-3">
                  <div className="flex justify-end gap-2">
                    <ActionDialog
                      trigger={
                        <Button
                          size="sm"
                          variant="outline"
                          disabled={!hydrated}
                        >
                          {t("cowork.w.restore")}
                        </Button>
                      }
                      title={t("cowork.w.restore")}
                      description={
                        <p>
                          {t("cowork.restoreSaid", {
                            name: row.title,
                            path: row.from,
                          })}
                        </p>
                      }
                      action={restoreCoworkNode}
                      initialState={idle}
                      fields={{ org, id: row.id }}
                      confirmLabel={t("cowork.w.restore")}
                      dismissLabel={t("cowork.dismiss")}
                      pendingLabel={t("cowork.pending")}
                      done={done}
                    />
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
                  </div>
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
