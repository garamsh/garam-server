"use client";

import { LocalTime } from "@/components/local-time";
import type { CoworkNode } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import {
  PurgeDialog,
  RestoreDialog,
} from "../../../../_components/cowork/dialogs";

/**
 * What is in the trash: each node with the drawer it came from and,
 * for a caller who may write, Restore and Delete for good.
 */
export function TrashList({
  org,
  nodes,
  mayWrite,
  locale,
}: {
  org: string;
  nodes: readonly CoworkNode[];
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
          {nodes.map((node) => {
            const from = node.trashedFrom || t("cowork.top");
            return (
              <tr key={node.id} className="border-b last:border-b-0">
                <td className="px-4 py-3 font-medium">{node.name}</td>
                <td className="px-4 py-3">{t(`cowork.type.${node.type}`)}</td>
                <td className="px-4 py-3">{from}</td>
                <td className="px-4 py-3">
                  <LocalTime value={node.changedAt} locale={locale} />
                </td>
                {mayWrite && (
                  <td className="px-4 py-3">
                    <div className="flex justify-end gap-2">
                      <RestoreDialog
                        org={org}
                        id={node.id}
                        name={node.name}
                        from={from}
                        trigger={
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={!hydrated}
                          >
                            {t("cowork.restore")}
                          </Button>
                        }
                      />
                      <PurgeDialog
                        org={org}
                        id={node.id}
                        name={node.name}
                        trigger={
                          <Button
                            size="sm"
                            variant="destructive"
                            disabled={!hydrated}
                          >
                            {t("cowork.purge")}
                          </Button>
                        }
                      />
                    </div>
                  </td>
                )}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
