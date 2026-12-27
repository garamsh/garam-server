"use client";

import { History } from "lucide-react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { JsonDiff } from "@/components/json-diff";
import { StatusDot } from "@/components/status-dot";
import type { IamPolicyBody, IamPolicyKind } from "@/features/orgs";
import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";

import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../../../../../_components/empty-state";
import { MakeDefaultDialog } from "./make-default-dialog";
import { PolicyBody, bodyText, useLaidOut } from "./policy-body";

/** One stored version as the table shows it. */
export type VersionRow = {
  version: number;
  body: IamPolicyBody;
  /** Who wrote it, as the policy service names them. */
  author: string;
};

/** What every row's make-default control needs to know. */
export type VersionTableContext = {
  org: string;
  policy: string;
  kind: IamPolicyKind;
  defaultVersion: number;
  /** The default version's body, or undefined if it was not stored. */
  defaultBody: IamPolicyBody | undefined;
  active: boolean;
  /** Whether making a version the default is offered. */
  canWrite: boolean;
};

/** The version's body laid out, or what it changes of the default. */
function Compared({
  row,
  context,
}: {
  row: VersionRow;
  context: VersionTableContext;
}) {
  const t = useTranslator();
  const against =
    row.version === context.defaultVersion ? undefined : context.defaultBody;
  const texts = useLaidOut(
    context.org,
    context.kind,
    against === undefined
      ? [bodyText(row.body)]
      : [bodyText(row.body), bodyText(against)],
  );
  if (texts === null) {
    return (
      <p className="text-muted-foreground">{t("permissions.editor.reading")}</p>
    );
  }
  const [text, defaultText] = texts;
  if (defaultText === undefined) {
    return (
      <PolicyBody
        body={
          row.body.kind === "role-link"
            ? row.body
            : { kind: row.body.kind, text }
        }
      />
    );
  }
  return (
    <JsonDiff
      before={defaultText}
      after={text}
      beforeLabel={t("permissions.default.current", {
        version: context.defaultVersion,
      })}
      afterLabel={t("permissions.default.target", { version: row.version })}
    />
  );
}

/** One version's body, against the default where it is not it. */
function CompareDialog({
  row,
  context,
}: {
  row: VersionRow;
  context: VersionTableContext;
}) {
  const t = useTranslator();
  const isDefault = row.version === context.defaultVersion;
  const diffed = !isDefault && context.defaultBody !== undefined;
  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button type="button" variant="ghost" size="sm">
          {diffed
            ? t("permissions.versions.compare")
            : t("permissions.versions.view")}
          <span className="sr-only"> v{row.version}</span>
        </Button>
      </DialogTrigger>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>
            {t("permissions.versions.dialogTitle", { version: row.version })}
          </DialogTitle>
          <DialogDescription>
            {t("permissions.versions.writtenBy", { author: row.author })}{" "}
            {isDefault
              ? t("permissions.versions.isDefault")
              : t("permissions.versions.against", {
                  version: context.defaultVersion,
                })}
          </DialogDescription>
        </DialogHeader>
        <Compared row={row} context={context} />
      </DialogContent>
    </Dialog>
  );
}

function columns(
  t: Translate,
  context: VersionTableContext,
): ColumnDef<VersionRow, unknown>[] {
  return [
    {
      id: "version",
      header: t("permissions.versions.version"),
      accessorFn: (row) => row.version,
      cell: ({ row }) => (
        <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span className="font-mono font-medium tabular-nums">
            v{row.original.version}
          </span>
          {row.original.version === context.defaultVersion && (
            <StatusDot
              tone={context.active ? "ok" : "neutral"}
              label={
                context.active
                  ? t("permissions.versions.inUse")
                  : t("permissions.versions.default")
              }
            />
          )}
        </span>
      ),
    },
    {
      id: "author",
      header: t("permissions.versions.author"),
      accessorFn: (row) => row.author,
      cell: ({ row }) => (
        <span className="wrap-anywhere text-table">{row.original.author}</span>
      ),
    },
    {
      id: "actions",
      header: () => (
        <span className="sr-only">{t("permissions.versions.actions")}</span>
      ),
      enableSorting: false,
      cell: ({ row }) => (
        <span className="flex flex-wrap items-center justify-end gap-1">
          <CompareDialog row={row.original} context={context} />
          {context.canWrite &&
            row.original.version !== context.defaultVersion && (
              <MakeDefaultDialog
                org={context.org}
                policy={context.policy}
                kind={context.kind}
                current={context.defaultVersion}
                currentText={
                  context.defaultBody === undefined
                    ? null
                    : bodyText(context.defaultBody)
                }
                target={row.original.version}
                targetText={bodyText(row.original.body)}
                active={context.active}
              />
            )}
        </span>
      ),
    },
  ];
}

/**
 * A policy's versions, newest first. The default is marked, and every
 * other one can be compared with it and made the default, a rollback
 * where it is older.
 */
export function VersionTable({
  rows,
  context,
}: {
  rows: VersionRow[];
  context: VersionTableContext;
}) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("permissions.versions.table")}
      columns={columns(t, context)}
      data={[...rows].sort((a, b) => b.version - a.version)}
      getRowId={(row) => String(row.version)}
      empty={
        <EmptyState icon={History} title={t("permissions.versions.empty")} />
      }
    />
  );
}
