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

import { ActionDialog } from "../../../../../_components/action-dialog";
import { ROLE_LABEL, type OrgRole } from "../../../../../_components/org-role";

const updateState: UpdateOrgMemberState = { status: "idle" };
const removeState: RemoveOrgMemberState = { status: "idle" };
const transferState: TransferOrgOwnershipState = { status: "idle" };
const leaveState: LeaveOrgState = { status: "idle" };

/** What each role lets its holder do, as the role dialog says it. */
const ROLE_EFFECT: Record<OrgRole, string> = {
  owner: "An owner manages the organization, its owners and its deletion.",
  admin: "An admin manages members, teams and projects.",
  member: "A member uses what the organization shares with them.",
};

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
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" disabled={!hydrated}>
          Make {ROLE_LABEL[role].toLowerCase()}
        </Button>
      }
      title={`Make ${name} ${ROLE_LABEL[role].toLowerCase()}?`}
      description={<p>{ROLE_EFFECT[role]}</p>}
      action={updateOrgMember}
      initialState={updateState}
      fields={{ org, member, role }}
      confirmLabel={`Make ${ROLE_LABEL[role].toLowerCase()}`}
      pendingLabel="Changing…"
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
