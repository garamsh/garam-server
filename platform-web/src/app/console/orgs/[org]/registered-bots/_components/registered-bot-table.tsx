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

import { isolationLabel, placeLabel } from "./bot-place";

const TONE: Record<RegisteredBot["state"], StatusTone> = {
  requested: "warn",
  invited: "info",
  active: "ok",
  ended: "neutral",
};

/**
 * Registered bots as a table: each bot's place and isolation beside its
 * state, a place change since acceptance, and the way into its review.
 * Nothing in a row refuses a bot for where it runs.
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
      id: "place",
      header: t("registeredBots.colPlace"),
      accessorFn: (bot) => placeLabel(t, bot),
      cell: ({ row }) => (
        <div className="flex flex-col">
          <span>{placeLabel(t, row.original)}</span>
          {row.original.runsOn !== undefined && (
            <span className="text-xs text-muted-foreground">
              {t(`registeredBots.notice.${row.original.runsOn}`)}
            </span>
          )}
        </div>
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
