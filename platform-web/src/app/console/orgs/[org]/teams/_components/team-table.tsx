"use client";

import Link from "next/link";
import { UsersRound } from "lucide-react";

import { CopyId } from "@/components/copy-id";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { Badge } from "@garam/design/ui/badge";

import { EmptyState } from "../../../../_components/empty-state";
import { orgHref } from "../../../../_components/navigation";
import type { Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";
import { roleLabel, type OrgRole } from "../../../../_components/role-label";

/** One team as its row shows it. */
export type TeamRow = {
  name: string;
  /** The segment the team's URL carries (ADR-0011). */
  identifier: string;
  roles: readonly OrgRole[];
  /** The roles the team gives its members on the organization or a project. */
  grants: readonly {
    role: OrgRole;
    resourceGrn: string;
    resourceName: string;
  }[];
};

function columns(org: string, t: Translate): ColumnDef<TeamRow, unknown>[] {
  return [
    {
      id: "team",
      header: t("teams.col.group"),
      accessorFn: (team) => `${team.name} ${team.identifier}`,
      sortingFn: (a, b) => a.original.name.localeCompare(b.original.name),
      cell: ({ row: { original: team } }) => (
        // The gap keeps the name link and the CopyId each a 24px
        // target apart (WCAG 2.2 SC 2.5.8).
        <div className="flex min-w-0 flex-col gap-2">
          <Link
            href={`${orgHref(org, "teams")}/${team.identifier}`}
            className="font-medium underline-offset-4 hover:underline focus-visible:underline"
          >
            {team.name}
          </Link>
          <CopyId value={team.identifier} label={team.name} className="flex" />
        </div>
      ),
    },
    {
      id: "roles",
      header: t("teams.col.roles"),
      accessorFn: (team) =>
        team.roles.map((role) => roleLabel(t, role)).join(" "),
      enableSorting: false,
      cell: ({ row: { original: team } }) =>
        team.roles.length === 0 ? (
          <span className="text-muted-foreground">{t("teams.col.none")}</span>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            {team.roles.map((role) => (
              <Badge key={role} variant="secondary">
                {roleLabel(t, role)}
              </Badge>
            ))}
          </div>
        ),
    },
    {
      id: "access",
      header: t("teams.col.access"),
      accessorFn: (team) =>
        team.grants
          .map((grant) => `${roleLabel(t, grant.role)} ${grant.resourceName}`)
          .join(" "),
      enableSorting: false,
      cell: ({ row: { original: team } }) =>
        team.grants.length === 0 ? (
          <span className="text-muted-foreground">{t("teams.col.none")}</span>
        ) : (
          <div className="flex flex-wrap gap-1.5">
            {team.grants.map((grant) => (
              <Badge key={grant.resourceGrn} variant="secondary">
                {t("teams.col.grant", {
                  role: roleLabel(t, grant.role),
                  name: grant.resourceName,
                })}
              </Badge>
            ))}
          </div>
        ),
    },
  ];
}

/**
 * The organization's groups by name, each linking to its own page, with
 * the identifier beneath to copy, the roles each grants its members on
 * itself, and the access it gives them on the organization or a
 * project (ADR-0363).
 */
export function TeamTable({
  org,
  teams,
  emptyAction,
}: {
  org: string;
  teams: readonly TeamRow[];
  /** The page's create action, offered by the empty state. */
  emptyAction?: React.ReactNode;
}) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("teams.title")}
      columns={columns(org, t)}
      data={[...teams]}
      getRowId={(team) => team.identifier}
      search={{ placeholder: t("teams.search") }}
      empty={
        <EmptyState
          icon={UsersRound}
          title={t("teams.empty")}
          action={emptyAction}
        />
      }
    />
  );
}
