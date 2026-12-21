"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import { DataTable, type ColumnDef } from "@/components/data-table";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import {
  revokeInvitation,
  type RevokeInvitationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";

import { useUndo } from "../../../../_components/undo-toast";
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

/**
 * Cancels one invitation, eight seconds after the press unless taken
 * back: a cancelled link cannot be revived, so nothing is sent before
 * then and the row is hidden meanwhile.
 */
function CancelInvitation({
  org,
  id,
  onHide,
}: {
  org: string;
  id: string;
  onHide: (hidden: boolean) => void;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const router = useRouter();
  const { defer } = useUndo();
  return (
    <div className="flex justify-end">
      <Button
        variant="ghost"
        size="sm"
        disabled={!hydrated}
        onClick={() => {
          onHide(true);
          const form = new FormData();
          form.set("org", org);
          form.set("invitation", id);
          defer({
            message: t("undo.cancelling"),
            done: t("undo.cancelled"),
            commit: async () => {
              const state = await revokeInvitation(initialState, form);
              return state.status === "revoked"
                ? { ok: true }
                : {
                    ok: false,
                    message: state.status === "error" ? state.message : "",
                  };
            },
            onUndo: () => onHide(false),
            onSettled: (result) => {
              if (!result.ok) onHide(false);
              router.refresh();
            },
          });
        }}
      >
        {t("admin.members.cancel")}
      </Button>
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
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  const shown = invitations.filter((invitation) => !hidden.has(invitation.id));
  if (shown.length === 0) return null;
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
      cell: ({ row }) => (
        <CancelInvitation
          org={org}
          id={row.original.id}
          onHide={(hide) =>
            setHidden((all) => {
              const next = new Set(all);
              if (hide) next.add(row.original.id);
              else next.delete(row.original.id);
              return next;
            })
          }
        />
      ),
    },
  ];

  return (
    <Section title={t("admin.members.pending")} count={shown.length} region>
      <DataTable
        label={t("admin.members.pending")}
        columns={columns}
        data={shown}
        getRowId={(invitation) => invitation.id}
        empty={null}
      />
    </Section>
  );
}
