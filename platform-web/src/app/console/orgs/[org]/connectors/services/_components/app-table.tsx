"use client";

import { Blocks } from "lucide-react";
import Link from "next/link";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot } from "@/components/status-dot";

import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../../../../../_components/empty-state";
import { INSTANCES_LABEL } from "./app-labels";
import { InstallDialog, type InstallableApp } from "./install-dialog";

/** One app a row shows: the app and whether the organization installed it. */
export type AppRow = InstallableApp & { installed: boolean };

/**
 * The apps the organization may install, one row each: what it is, how
 * many instances it runs, and either the page of its installation or
 * the way to install it. `projects` are the choices of an install's
 * scope; `canInstall` is false only where the server denied installing.
 */
/** Folds a name or an identifier to its letters and digits alone. */
const fold = (text: string) =>
  text.toLowerCase().replace(/[^\p{L}\p{N}]/gu, "");

/**
 * Whether the name already reads as the identifier, as "garam-bot
 * connector" does "garam-bot-connector": the second line would say it
 * again, and the search still matches the identifier.
 */
const namesSlug = (app: { name: string; slug: string }) =>
  fold(app.name) === fold(app.slug);

export function AppTable({
  org,
  appsHref,
  apps,
  projects,
  canInstall,
}: {
  org: string;
  appsHref: string;
  apps: AppRow[];
  projects: { grn: string; name: string }[];
  canInstall: boolean;
}) {
  const t = useTranslator();
  const columns: ColumnDef<AppRow, unknown>[] = [
    {
      id: "app",
      accessorFn: (row) => `${row.name} ${row.slug} ${row.description}`,
      header: t("apps.col.app"),
      cell: ({ row }) => (
        <div className="flex min-w-0 flex-col py-1.5">
          <span className="font-medium wrap-anywhere">{row.original.name}</span>
          {!namesSlug(row.original) && (
            <span className="font-mono text-xs text-muted-foreground">
              {row.original.slug}
            </span>
          )}
          {row.original.description && (
            <span className="text-muted-foreground">
              {row.original.description}
            </span>
          )}
        </div>
      ),
    },
    {
      id: "instances",
      accessorFn: (row) => t(INSTANCES_LABEL[row.instances]),
      header: t("apps.col.instances"),
      cell: ({ row }) => t(INSTANCES_LABEL[row.original.instances]),
    },
    {
      id: "installed",
      accessorFn: (row) =>
        row.installed ? t("apps.installed") : t("apps.notInstalled"),
      header: t("apps.col.installation"),
      cell: ({ row }) =>
        row.original.installed ? (
          <span className="flex flex-wrap items-center gap-x-3">
            <StatusDot tone="ok" label={t("apps.installed")} />
            <Link
              href={`${appsHref}/${row.original.slug}`}
              className="underline-offset-4 hover:underline"
              aria-label={t("apps.openNamed", { name: row.original.name })}
            >
              {t("apps.open")}
            </Link>
          </span>
        ) : canInstall ? (
          <InstallDialog org={org} app={row.original} projects={projects} />
        ) : (
          <StatusDot tone="neutral" label={t("apps.notInstalled")} />
        ),
    },
  ];

  return (
    <DataTable
      label={t("apps.table")}
      columns={columns}
      data={apps}
      getRowId={(row) => row.slug}
      search={{ placeholder: t("apps.search") }}
      empty={<EmptyState icon={Blocks} title={t("apps.empty")} />}
    />
  );
}
