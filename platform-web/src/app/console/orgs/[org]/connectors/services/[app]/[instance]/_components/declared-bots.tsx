"use client";

import { Bot } from "lucide-react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot } from "@/components/status-dot";
import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../../../../../../../_components/empty-state";
import type { DeclaredBotState } from "./declared-bot-state";

/** One declared bot a row shows. */
export type DeclaredBotRow = {
  id: string;
  name: string;
  state: DeclaredBotState;
};

/**
 * The bots declared on an instance, each by its name with its one state.
 * Declaring is the CLI's, so the list has no action; search matches the
 * identifier a row does not show.
 */
export function DeclaredBots({ bots }: { bots: DeclaredBotRow[] }) {
  const t = useTranslator();
  const columns: ColumnDef<DeclaredBotRow, unknown>[] = [
    {
      id: "bot",
      accessorFn: (row) => `${row.name} ${row.id}`,
      header: t("apps.declared.bot"),
      cell: ({ row }) => (
        <span className="font-medium wrap-anywhere">{row.original.name}</span>
      ),
    },
    {
      id: "state",
      header: t("apps.declared.status"),
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row }) => {
        const { tone, label, sentence } = row.original.state;
        return (
          <div className="flex flex-col py-1.5">
            <StatusDot tone={tone} label={label} />
            <span className="text-xs text-muted-foreground">{sentence}</span>
          </div>
        );
      },
    },
  ];

  return (
    <DataTable
      label={t("apps.declared.table")}
      columns={columns}
      data={bots}
      getRowId={(row) => row.id}
      search={{ placeholder: t("apps.declared.search") }}
      empty={<EmptyState icon={Bot} title={t("apps.declared.empty")} />}
    />
  );
}
