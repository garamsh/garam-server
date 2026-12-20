"use client";

import { FolderGit2 } from "lucide-react";
import Link from "next/link";

import { CopyId } from "@/components/copy-id";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { Badge } from "@garam/design/ui/badge";
import type { Project } from "@/features/orgs";

import { roleLabel } from "../../../../_components/role-label";
import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";
import { EmptyState } from "../../../../_components/empty-state";

/** One row: the project and the identifier its paths take. */
export type ProjectRow = {
  name: string;
  identifier: string;
  roles: Project["roles"];
};

const columns = (
  org: string,
  t: Translate,
): ColumnDef<ProjectRow, unknown>[] => [
  {
    accessorKey: "name",
    header: t("projects.col.name"),
    cell: ({ row }) => (
      <Link
        href={`/console/orgs/${org}/projects/${row.original.identifier}`}
        className="font-medium wrap-anywhere underline-offset-4 hover:underline focus-visible:underline"
      >
        {row.original.name}
      </Link>
    ),
  },
  {
    accessorKey: "identifier",
    header: t("projects.col.identifier"),
    enableSorting: false,
    cell: ({ row }) => (
      <CopyId value={row.original.identifier} label={row.original.name} />
    ),
  },
  {
    id: "roles",
    header: t("projects.col.roles"),
    enableSorting: false,
    enableGlobalFilter: false,
    cell: ({ row }) =>
      row.original.roles.length === 0 ? (
        <span className="text-muted-foreground">{t("projects.col.none")}</span>
      ) : (
        <span className="flex flex-wrap gap-1.5">
          {row.original.roles.map((role) => (
            <Badge key={role} variant="secondary">
              {roleLabel(t, role)}
            </Badge>
          ))}
        </span>
      ),
  },
];

/**
 * The organization's projects by name, each with the identifier an
 * agent's address names it by and the roles it grants its own members.
 */
export function ProjectTable({
  org,
  rows,
  emptyAction,
}: {
  org: string;
  rows: ProjectRow[];
  /** The page's create action, offered by the empty state. */
  emptyAction?: React.ReactNode;
}) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("projects.title")}
      columns={columns(org, t)}
      data={rows}
      getRowId={(row) => row.identifier}
      search={{ placeholder: t("projects.search") }}
      empty={
        <EmptyState
          icon={FolderGit2}
          title={t("projects.empty")}
          action={emptyAction}
        />
      }
    />
  );
}
