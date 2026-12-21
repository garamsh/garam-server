"use client";

import { ScrollText } from "lucide-react";

import { CopyId } from "@/components/copy-id";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { Time } from "@/components/time";
import type { AuditRecord } from "@/features/orgs";
import { parseGrn } from "@/lib/grn";

import type { MessageKey, Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../../../../_components/empty-state";

const KIND_LABEL: Record<AuditRecord["kind"], MessageKey> = {
  write: "audit.kind.write",
  denial: "audit.kind.denial",
  "denial-overflow": "audit.kind.denial-overflow",
};

/**
 * What a record adds to its outcome. A write's step is the version it
 * wrote or moved to, from the default it moved from where there was
 * one; a removal names no version, so it adds none. A denial's count
 * is how many identical denials it holds, and an overflow record's the
 * denials of its UTC day that were not stored.
 */
function detail(t: Translate, record: AuditRecord): string | null {
  switch (record.kind) {
    case "write":
      if (record.versionTo === 0) return null;
      return record.versionFrom === 0
        ? t("audit.versionTo", { to: record.versionTo })
        : t("audit.versionRange", {
            from: record.versionFrom,
            to: record.versionTo,
          });
    case "denial":
      return record.count > 1
        ? t("audit.times", { count: record.count })
        : t("audit.once");
    case "denial-overflow":
      return record.day
        ? t("audit.notStoredOn", {
            count: record.count,
            day: record.day.slice(0, 10),
          })
        : t("audit.notStored", { count: record.count });
  }
}

/**
 * A GRN as a row reads it: its own type and identifier, since every
 * one on this page is the organization's. A pattern or anything else
 * that spells no GRN is read whole.
 */
function shortName(value: string): string {
  const grn = parseGrn(value);
  return grn === null ? value : `${grn.serviceType}/${grn.identifier}`;
}

/** How wide an identifier runs before it is cut, whole on hover. */
const ID_WIDTH = "max-w-48";

const columns = (t: Translate): ColumnDef<AuditRecord, unknown>[] => [
  {
    id: "time",
    header: t("audit.col.when"),
    enableSorting: false,
    cell: ({ row }) => <Time value={row.original.lastAt} />,
  },
  {
    id: "who",
    header: t("audit.col.who"),
    enableSorting: false,
    accessorFn: (record) => record.subject,
    cell: ({ row }) =>
      row.original.kind === "denial-overflow" ? (
        <span className="text-muted-foreground">{t("audit.notRecorded")}</span>
      ) : row.original.subject === "" ? (
        <span className="text-muted-foreground">{t("audit.notRecorded")}</span>
      ) : (
        <CopyId
          value={row.original.subject}
          className={ID_WIDTH}
          shown={shortName(row.original.subject)}
          label={t("audit.subjectLabel")}
        />
      ),
  },
  {
    id: "action",
    header: t("audit.col.action"),
    enableSorting: false,
    accessorFn: (record) => `${t(KIND_LABEL[record.kind])} ${record.action}`,
    cell: ({ row }) => (
      <div className="flex min-w-0 flex-col items-start gap-1">
        {row.original.action !== "" && (
          <span className="font-mono text-xs">{row.original.action}</span>
        )}
        <span className="text-xs text-muted-foreground">
          {t(KIND_LABEL[row.original.kind])}
        </span>
      </div>
    ),
  },
  {
    id: "resource",
    header: t("audit.col.resource"),
    enableSorting: false,
    accessorFn: (record) => record.resource,
    cell: ({ row }) =>
      row.original.resource === "" ? (
        <span className="text-muted-foreground">{t("audit.none")}</span>
      ) : (
        <CopyId
          value={row.original.resource}
          className={ID_WIDTH}
          shown={shortName(row.original.resource)}
          label={t("audit.resourceLabel")}
        />
      ),
  },
  {
    id: "outcome",
    header: t("audit.col.outcome"),
    enableSorting: false,
    accessorFn: (record) => record.outcome,
    cell: ({ row }) => {
      const added = detail(t, row.original);
      return (
        <div className="flex flex-col items-start gap-1">
          {row.original.outcome !== "" && <span>{row.original.outcome}</span>}
          {added && (
            <span className="text-xs text-muted-foreground tabular-nums">
              {added}
            </span>
          )}
        </div>
      );
    },
  },
  {
    id: "policies",
    header: t("audit.col.policies"),
    enableSorting: false,
    accessorFn: (record) => record.policyIds.join(" "),
    cell: ({ row }) =>
      row.original.policyIds.length === 0 ? (
        <span className="text-muted-foreground">{t("audit.none")}</span>
      ) : (
        <div className="flex flex-col items-start gap-1">
          {row.original.policyIds.map((id) => (
            <CopyId
              key={id}
              value={id}
              className={ID_WIDTH}
              shown={shortName(id)}
              label={t("audit.policyLabel")}
            />
          ))}
        </div>
      ),
  },
];

/**
 * One page of the organization's audit records, as the service ordered
 * them: newest first. A column does not sort, because a sort would
 * reorder one page and read as the order of all of them.
 */
export function AuditTable({ records }: { records: AuditRecord[] }) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("audit.table")}
      columns={columns(t)}
      data={records}
      getRowId={(record) => String(record.id)}
      search={{ placeholder: t("audit.search") }}
      empty={<EmptyState icon={ScrollText} title={t("audit.empty")} />}
    />
  );
}
