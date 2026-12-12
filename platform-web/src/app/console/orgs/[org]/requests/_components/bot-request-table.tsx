"use client";

import { LocalTime } from "@/components/local-time";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot, type StatusTone } from "@/components/status-dot";
import type { BotCreationRequest } from "@/features/orgs";
import { slugFromGrn } from "@/lib/grn";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";

import { WithdrawRequest } from "./withdraw-request";

const TONE: Record<BotCreationRequest["state"], StatusTone> = {
  asked: "warn",
  accepted: "ok",
  refused: "neutral",
  withdrawn: "neutral",
  lapsed: "neutral",
};

/**
 * Requests as a table: who was asked for which bot, the SOUL asked
 * for, who owns the result (always the organization), and the bot an
 * acceptance created. A request still waiting can be withdrawn.
 */
export function BotRequestTable({
  org,
  requests,
  locale,
  label,
  empty,
  mayWithdraw,
}: {
  org: string;
  requests: BotCreationRequest[];
  locale: Locale;
  label: string;
  empty: string;
  mayWithdraw: boolean;
}) {
  const t = translator(locale);
  const columns: ColumnDef<BotCreationRequest, unknown>[] = [
    {
      id: "name",
      header: t("botRequests.colName"),
      accessorFn: (request) => request.name,
      cell: ({ row }) => (
        <div className="flex flex-col gap-1">
          <span>{row.original.name}</span>
          {row.original.bot !== undefined && (
            <span className="text-xs text-muted-foreground">
              {t("botRequests.bot", { bot: slugFromGrn(row.original.bot) })}
            </span>
          )}
          <details>
            <summary className="cursor-pointer text-xs text-muted-foreground">
              {t("botRequests.soulShown")}
            </summary>
            <p className="whitespace-pre-wrap text-sm">{row.original.soul}</p>
          </details>
        </div>
      ),
    },
    {
      id: "person",
      header: t("botRequests.colPerson"),
      accessorFn: (request) => request.person.name,
    },
    {
      id: "by",
      header: t("botRequests.colBy"),
      accessorFn: (request) => request.requestedBy.name,
    },
    {
      id: "state",
      header: t("botRequests.colState"),
      accessorFn: (request) => request.state,
      cell: ({ row }) => (
        <StatusDot
          tone={TONE[row.original.state]}
          label={t(`botRequests.state.${row.original.state}`)}
        />
      ),
    },
    {
      id: "owner",
      header: t("botRequests.colOwner"),
      accessorFn: (request) => t(`botRequests.ownedBy.${request.ownedBy}`),
    },
    {
      id: "answered",
      header: t("botRequests.colAnswered"),
      accessorFn: (request) => request.decidedAt ?? "",
      cell: ({ row }) =>
        row.original.decidedAt === undefined ? null : (
          <LocalTime value={row.original.decidedAt} locale={locale} />
        ),
    },
    {
      id: "withdraw",
      header: () => (
        <span className="sr-only">{t("botRequests.withdraw")}</span>
      ),
      enableSorting: false,
      cell: ({ row }) =>
        mayWithdraw && row.original.state === "asked" ? (
          <div className="flex justify-end">
            <WithdrawRequest
              org={org}
              request={row.original.id}
              locale={locale}
            />
          </div>
        ) : null,
    },
  ];

  return (
    <DataTable
      label={label}
      columns={columns}
      data={requests}
      getRowId={(request) => request.id}
      empty={<p className="text-muted-foreground">{empty}</p>}
    />
  );
}
