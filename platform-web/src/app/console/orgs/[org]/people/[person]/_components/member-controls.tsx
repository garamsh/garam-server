"use client";

import { Button } from "@garam/design/ui/button";
import {
  leaveOrg,
  removeOrgMember,
  transferOrgOwnership,
  updateOrgMember,
  type LeaveOrgState,
  type RemoveOrgMemberState,
  type TransferOrgOwnershipState,
  type UpdateOrgMemberState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../_components/action-dialog";
import { roleLabel, type OrgRole } from "../../../../../_components/role-label";

const updateState: UpdateOrgMemberState = { status: "idle" };
const removeState: RemoveOrgMemberState = { status: "idle" };
const transferState: TransferOrgOwnershipState = { status: "idle" };
const leaveState: LeaveOrgState = { status: "idle" };

/** Changes the member to one other role, after naming what it means. */
export function ChangeRole({
  org,
  member,
  name,
  role,
}: {
  org: string;
  member: string;
  name: string;
  role: OrgRole;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const label = roleLabel(t, role).toLowerCase();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" disabled={!hydrated}>
          {t("shared.makeRole", { role: label })}
        </Button>
      }
      title={t("shared.makeRoleTitle", { name, role: label })}
      description={<p>{t(`shared.roleEffect.${role}`)}</p>}
      action={updateOrgMember}
      initialState={updateState}
      fields={{ org, member, role }}
      confirmLabel={t("shared.makeRole", { role: label })}
      pendingLabel={t("shared.makeRolePending")}
      done={(state) => state.status === "updated"}
    />
  );
}

/** Removes the member from the organization and its teams and projects. */
export function RemoveMember({
  org,
  member,
  name,
}: {
  org: string;
  member: string;
  name: string;
}) {
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!hydrated}
          aria-label={`Remove ${name} from the organization`}
        >
          Remove member
        </Button>
      }
      title={`Remove ${name} from the organization?`}
      description={
        <p>
          They lose their place in every team and project of this organization
          at once. Their other organizations stay as they are.
        </p>
      }
      action={removeOrgMember}
      initialState={removeState}
      fields={{ org, member }}
      confirmLabel="Remove member"
      pendingLabel="Removing…"
      destructive
      done={(state) => state.status === "removed"}
    />
  );
}

/** Hands the caller's ownership to the member. */
export function TransferOwnership({
  org,
  member,
  name,
}: {
  org: string;
  member: string;
  name: string;
}) {
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" size="sm" disabled={!hydrated}>
          Transfer ownership
        </Button>
      }
      title={`Hand your ownership to ${name}?`}
      description={
        <p>
          {name} becomes an owner and you take the role they hold now. Other
          owners stay as they are.
        </p>
      }
      action={transferOrgOwnership}
      initialState={transferState}
      fields={{ org, to: member }}
      confirmLabel="Transfer ownership"
      pendingLabel="Transferring…"
      destructive
      done={(state) => state.status === "transferred"}
    />
  );
}

/** Takes the caller out of the organization. */
export function LeaveOrganization({ org }: { org: string }) {
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" size="sm" disabled={!hydrated}>
          Leave organization
        </Button>
      }
      title="Leave this organization?"
      description={
        <p>
          You lose your place in its teams and projects and cannot return
          without a new invitation. The last owner cannot leave.
        </p>
      }
      action={leaveOrg}
      initialState={leaveState}
      fields={{ org }}
      confirmLabel="Leave organization"
      pendingLabel="Leaving…"
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}
