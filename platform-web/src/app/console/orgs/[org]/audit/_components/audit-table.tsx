"use client";

import { ScrollText } from "lucide-react";
import { useState } from "react";

import { CopyId } from "@/components/copy-id";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { Time } from "@/components/time";
import type { AuditRecord } from "@/features/orgs";
import { parseGrn } from "@/lib/grn";
import { Button } from "@garam/design/ui/button";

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

/**
 * What the organization calls a GRN's object, by `type/identifier`: its
 * people, teams, projects, bots, policies and the organization itself,
 * read on the server. A GRN whose object is gone or unread has no name
 * here and is read by its type and identifier.
 */
export type AuditNames = Readonly<Record<string, string>>;

/** The key a GRN is named under in `AuditNames`. */
export function nameKey(value: string): string | null {
  const grn = parseGrn(value);
  return grn === null ? null : `${grn.serviceType}/${grn.identifier}`;
}

/**
 * One end of a record: its name where the organization has one, with
 * the whole identifier behind a copy button, and else the short reading
 * of it.
 */
function Party({
  value,
  names,
  label,
  className,
}: {
  value: string;
  names: AuditNames;
  label: string;
  className?: string;
}) {
  const key = nameKey(value);
  const name = key === null ? undefined : names[key];
  if (name === undefined) {
    return (
      <CopyId
        value={value}
        className={className}
        shown={shortName(value)}
        label={label}
      />
    );
  }
  return (
    <span className="inline-flex min-w-0 max-w-full items-center gap-1">
      <span className="truncate">{name}</span>
      <CopyId value={value} shown="" label={name} />
    </span>
  );
}

/** How wide an identifier runs before it is cut, whole on hover. */
const ID_WIDTH = "max-w-48";

const columns = (
  t: Translate,
  names: AuditNames,
): ColumnDef<AuditRecord, unknown>[] => [
  {
    id: "time",
    header: t("audit.col.when"),
    enableSorting: false,
    meta: { className: "hidden sm:table-cell" },
    cell: ({ row }) => <Time value={row.original.lastAt} />,
  },
  {
    id: "who",
    header: t("audit.col.who"),
    enableSorting: false,
    accessorFn: (record) => record.subject,
    cell: ({ row }) => (
      <div className="flex min-w-0 flex-col items-start gap-1">
        {row.original.kind === "denial-overflow" ? (
          <span className="text-muted-foreground">
            {t("audit.notRecorded")}
          </span>
        ) : row.original.subject === "" ? (
          <span className="text-muted-foreground">{t("audit.system")}</span>
        ) : (
          <Party
            value={row.original.subject}
            names={names}
            className={ID_WIDTH}
            label={t("audit.subjectLabel")}
          />
        )}
        {/* Below 640px the target and the time move under the actor. */}
        <span className="flex min-w-0 max-w-full items-center gap-1 text-xs text-muted-foreground sm:hidden">
          {row.original.resource !== "" && (
            <Party
              value={row.original.resource}
              names={names}
              className={ID_WIDTH}
              label={t("audit.resourceLabel")}
            />
          )}
          <Time value={row.original.lastAt} />
        </span>
      </div>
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
    meta: { className: "hidden sm:table-cell" },
    accessorFn: (record) => record.resource,
    cell: ({ row }) =>
      row.original.resource === "" ? (
        <span className="text-muted-foreground">{t("audit.none")}</span>
      ) : (
        <Party
          value={row.original.resource}
          names={names}
          className={ID_WIDTH}
          label={t("audit.resourceLabel")}
        />
      ),
  },
  {
    id: "outcome",
    header: t("audit.col.outcome"),
    enableSorting: false,
    meta: { className: "hidden sm:table-cell" },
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
    meta: { className: "hidden sm:table-cell" },
    accessorFn: (record) => record.policyIds.join(" "),
    cell: ({ row }) =>
      row.original.policyIds.length === 0 ? (
        <span className="text-muted-foreground">{t("audit.none")}</span>
      ) : (
        <div className="flex flex-col items-start gap-1">
          {row.original.policyIds.map((id) => (
            <Party
              key={id}
              value={id}
              names={names}
              className={ID_WIDTH}
              label={t("audit.policyLabel")}
            />
          ))}
        </div>
      ),
  },
];

/**
 * Whether a record is an app's own check of what it may do, such as an
 * installation asking to host a bot: the log keeps it, and the list
 * folds it away until asked, since opening Apps or Clusters makes one
 * each time and they would bury what people did.
 */
function isAppCheck(record: AuditRecord): boolean {
  return (
    record.kind === "denial" &&
    parseGrn(record.subject)?.serviceType === "installation"
  );
}

/**
 * One page of the organization's audit records, as the service ordered
 * them: newest first. A column does not sort, because a sort would
 * reorder one page and read as the order of all of them. Names stand in
 * the place of identifiers where the organization has one.
 */
export function AuditTable({
  records,
  names,
}: {
  records: AuditRecord[];
  names: AuditNames;
}) {
  const t = useTranslator();
  const [withApps, setWithApps] = useState(false);
  const folded = records.filter(isAppCheck);
  const shown = withApps ? records : records.filter((r) => !isAppCheck(r));
  return (
    <div className="flex flex-col gap-3">
      <DataTable
        label={t("audit.table")}
        columns={columns(t, names)}
        data={shown}
        getRowId={(record) => String(record.id)}
        search={{ placeholder: t("audit.search") }}
        empty={<EmptyState icon={ScrollText} title={t("audit.empty")} />}
      />
      {folded.length > 0 && (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="self-start"
          onClick={() => setWithApps((on) => !on)}
        >
          {withApps
            ? t("audit.hideApps")
            : t("audit.showApps", { count: folded.length })}
        </Button>
      )}
    </div>
  );
}
