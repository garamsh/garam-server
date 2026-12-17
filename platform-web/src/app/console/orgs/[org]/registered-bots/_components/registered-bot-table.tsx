"use client";

import Link from "next/link";

import { LocalTime } from "@/components/local-time";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { RegisteredBot } from "@/features/orgs";
import { translator } from "@/lib/messages";
import type { Locale } from "@/lib/locale";
import { slugFromGrn } from "@/lib/grn";
import { Button } from "@garam/design/ui/button";

import { isolationLabel } from "./bot-place";

const TONE: Record<RegisteredBot["state"], StatusTone> = {
  requested: "warn",
  active: "ok",
  ended: "neutral",
};

/**
 * Registered bots as a table: each bot's isolation beside its state, an
 * isolation change since acceptance, and the way into its review. Every
 * one runs on its owner's PC (garam ADR-0335), so no column says where.
 * Nothing in a row refuses a bot for how it runs.
 */
export function RegisteredBotTable({
  org,
  bots,
  locale,
  label,
  empty,
}: {
  org: string;
  bots: RegisteredBot[];
  locale: Locale;
  label: string;
  empty: string;
}) {
  const t = translator(locale);
  const columns: ColumnDef<RegisteredBot, unknown>[] = [
    { accessorKey: "name", header: t("registeredBots.colName") },
    {
      id: "owner",
      header: t("registeredBots.colOwner"),
      accessorFn: (bot) => bot.owner.name,
    },
    {
      id: "state",
      header: t("registeredBots.colState"),
      accessorFn: (bot) => bot.state,
      cell: ({ row }) => (
        <StatusDot
          tone={TONE[row.original.state]}
          label={t(`registeredBots.state.${row.original.state}`)}
        />
      ),
    },
    {
      id: "isolation",
      header: t("registeredBots.colIsolation"),
      accessorFn: (bot) => isolationLabel(t, bot),
    },
    {
      id: "changed",
      header: t("registeredBots.colChanged"),
      accessorFn: (bot) => bot.placeChangedAt ?? "",
      cell: ({ row }) =>
        row.original.placeChangedAt === undefined ? null : (
          <LocalTime value={row.original.placeChangedAt} locale={locale} />
        ),
    },
    {
      id: "review",
      header: () => (
        <span className="sr-only">{t("registeredBots.review")}</span>
      ),
      enableSorting: false,
      cell: ({ row }) => (
        <div className="flex justify-end">
          <Button asChild variant="ghost" size="sm">
            <Link
              href={`/console/orgs/${encodeURIComponent(org)}/registered-bots/${encodeURIComponent(slugFromGrn(row.original.grn))}`}
            >
              {t("registeredBots.review")}
            </Link>
          </Button>
        </div>
      ),
    },
  ];

  return (
    <DataTable
      label={label}
      columns={columns}
      data={bots}
      getRowId={(bot) => bot.grn}
      empty={<p className="text-muted-foreground">{empty}</p>}
    />
  );
}
