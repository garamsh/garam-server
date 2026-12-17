"use client";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import {
  revokeInvitation,
  type RevokeInvitationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";

import { ActionDialog } from "../../../../_components/action-dialog";
import { useTranslator } from "@/lib/messages/locale-context";
import { roleLabel, type OrgRole } from "../../../../_components/role-label";
import { Section } from "../../../../_components/section";

const initialState: RevokeInvitationState = { status: "idle" };

/** One pending invitation, its inviter already resolved to a name. */
export type PendingInvitationRow = {
  id: string;
  role: OrgRole;
  invitedBy: string;
  createdAt: string;
  expiresAt: string;
};

/** Cancels one invitation, after saying what stops working. */
function CancelInvitation({ org, id }: { org: string; id: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <div className="flex justify-end">
      <ActionDialog
        trigger={
          <Button variant="ghost" size="sm" disabled={!hydrated}>
            {t("admin.members.cancel")}
          </Button>
        }
        title={t("admin.members.cancelTitle")}
        description={<p>{t("admin.members.cancelBody")}</p>}
        action={revokeInvitation}
        initialState={initialState}
        fields={{ org, invitation: id }}
        confirmLabel={t("admin.members.cancel")}
        dismissLabel={t("admin.members.keep")}
        pendingLabel={t("admin.members.cancelling")}
        destructive
        done={(state) => state.status === "revoked"}
      />
    </div>
  );
}

/**
 * The invitations that can still be accepted (ADR-0136), each named by
 * who sent it and when, since a link is shown once and never again.
 * With none pending the part is not there at all: the list above is the
 * page's subject.
 */
export function PendingInvitations({
  org,
  invitations,
}: {
  org: string;
  invitations: PendingInvitationRow[];
}) {
  const t = useTranslator();
  if (invitations.length === 0) return null;
  const columns: ColumnDef<PendingInvitationRow, unknown>[] = [
    {
      accessorKey: "role",
      header: t("admin.members.role"),
      cell: ({ row }) => roleLabel(t, row.original.role),
    },
    { accessorKey: "invitedBy", header: t("admin.members.invitedBy") },
    {
      accessorKey: "createdAt",
      header: t("admin.members.sent"),
      cell: ({ row }) => <Time value={row.original.createdAt} />,
    },
    {
      accessorKey: "expiresAt",
      header: t("admin.members.expires"),
      cell: ({ row }) => <Time value={row.original.expiresAt} />,
    },
    {
      id: "actions",
      header: () => (
        <span className="sr-only">{t("admin.members.actions")}</span>
      ),
      enableSorting: false,
      cell: ({ row }) => <CancelInvitation org={org} id={row.original.id} />,
    },
  ];

  return (
    <Section
      title={t("admin.members.pending")}
      count={invitations.length}
      region
    >
      <DataTable
        label={t("admin.members.pending")}
        columns={columns}
        data={invitations}
        getRowId={(invitation) => invitation.id}
        empty={null}
      />
    </Section>
  );
}
