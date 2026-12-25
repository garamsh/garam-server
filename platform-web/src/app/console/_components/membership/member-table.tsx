"use client";

import { UsersRound } from "lucide-react";

import { CopyId } from "@/components/copy-id";
import { DataTable, type ColumnDef } from "@/components/data-table";
import { StatusDot } from "@/components/status-dot";
import type { Lookup, SubjectLabel } from "@/features/orgs";
import type { MessageKey, Translate } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { EmptyState } from "../empty-state";
import { RemoveMemberDialog } from "./remove-member-dialog";
import type { MembershipScope } from "./scope";

/** One membership as its row shows it, every phrase already chosen. */
export type MemberRow = {
  grn: string;
  identifier: string;
  /** Person, Agent or Unknown. */
  type: SubjectLabel;
  /** The member's name, or what stands in its place. */
  name: string;
  /** False where `name` stands in for one the page does not have. */
  named: boolean;
  /** How a sentence names the member. */
  sentence: string;
  lookup: Lookup;
  /** The list the member's name would come from, as a plural noun. */
  listed: "members" | "agents";
  /** The owner's name, for a registered bot (ADR-0309). */
  owner?: string;
};

/**
 * The row's type and the lists a name would come from, as the pages
 * send them, named for what each is. Both maps are total over their
 * inputs' unions, so every row's wording comes from the catalogue.
 */
const TYPE_LABEL: Record<SubjectLabel, MessageKey> = {
  Group: "console.membership.typeGroup",
  Member: "console.membership.typeMember",
  Agent: "console.membership.typeAgent",
  Unknown: "console.membership.typeUnknown",
};

const LISTED_LABEL: Record<MemberRow["listed"], MessageKey> = {
  members: "console.membership.unlistedMembers",
  agents: "console.membership.unlistedAgents",
};

function columns(
  t: Translate,
  org: string,
  scope: MembershipScope,
  removable: boolean,
): ColumnDef<MemberRow, unknown>[] {
  const shown: ColumnDef<MemberRow, unknown>[] = [
    {
      id: "member",
      header: t("console.membership.columnMember"),
      accessorFn: (member) => `${member.name} ${member.identifier}`,
      sortingFn: (a, b) => a.original.name.localeCompare(b.original.name),
      cell: ({ row: { original: member } }) => (
        <div className="flex min-w-0 flex-col gap-0.5 whitespace-normal">
          <span
            className={member.named ? "font-medium" : "text-muted-foreground"}
          >
            {member.name}
          </span>
          {member.owner !== undefined && (
            <span className="text-xs text-muted-foreground">
              {t("console.membership.owner", { owner: member.owner })}
            </span>
          )}
          {/* A person who left has no identifier shown (garam ADR-0420). */}
          {!(member.type === "Member" && member.lookup === "missing") && (
            <CopyId
              value={member.identifier}
              label={member.name}
              className="flex"
            />
          )}
        </div>
      ),
    },
    {
      id: "type",
      header: t("console.membership.columnType"),
      accessorFn: (member) => member.type,
      cell: ({ row: { original: member } }) => t(TYPE_LABEL[member.type]),
    },
    {
      id: "status",
      header: t("console.membership.columnStatus"),
      accessorFn: (member) => member.lookup,
      enableSorting: false,
      cell: ({ row: { original: member } }) =>
        member.lookup === "missing" ? (
          <StatusDot tone="danger" label={t("console.membership.missing")} />
        ) : member.lookup === "refused" ? (
          <span className="flex flex-col gap-0.5 whitespace-normal">
            <StatusDot
              tone="neutral"
              label={t("console.membership.notChecked")}
            />
            <span className="text-xs text-muted-foreground">
              {t("console.membership.listedRefused", {
                listed: t(LISTED_LABEL[member.listed]),
              })}
            </span>
          </span>
        ) : (
          <StatusDot tone="ok" label={t("console.membership.listed")} />
        ),
    },
  ];
  if (removable) {
    shown.push({
      id: "actions",
      header: () => (
        <span className="sr-only">{t("console.membership.columnActions")}</span>
      ),
      enableSorting: false,
      enableGlobalFilter: false,
      cell: ({ row: { original: member } }) => (
        <div className="flex justify-end">
          <RemoveMemberDialog
            org={org}
            scope={scope}
            member={member.grn}
            label={member.sentence}
          />
        </div>
      ),
    });
  }
  return shown;
}

/**
 * A group's or a project's members by name, type and whether the
 * organization still holds them, each removable from it where the
 * server allows it.
 *
 * A member without a name says so rather than lifting its identifier
 * into the name's place, and one the organization no longer holds is
 * marked rather than dropped: either would otherwise read as someone
 * the organization knows. One whose list the caller may not read is
 * marked unchecked, never missing.
 */
export function MemberTable({
  org,
  scope,
  removable,
  members,
}: {
  org: string;
  scope: MembershipScope;
  removable: boolean;
  members: readonly MemberRow[];
}) {
  const t = useTranslator();
  return (
    <DataTable
      label={t("console.membership.tableLabel", { name: scope.name })}
      columns={columns(t, org, scope, removable)}
      data={[...members]}
      getRowId={(member) => member.grn}
      search={{ placeholder: t("console.membership.searchPlaceholder") }}
      empty={
        <EmptyState
          icon={UsersRound}
          title={t("console.membership.emptyTitle")}
        />
      }
    />
  );
}
