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
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!hydrated}
          aria-label={t("people.member.removeAria", { name })}
        >
          {t("people.member.removeButton")}
        </Button>
      }
      title={t("people.member.removeTitle", { name })}
      description={<p>{t("people.member.removeBody")}</p>}
      action={removeOrgMember}
      initialState={removeState}
      fields={{ org, member }}
      confirmLabel={t("people.member.removeButton")}
      pendingLabel={t("people.member.removing")}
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
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" size="sm" disabled={!hydrated}>
          {t("people.member.transferButton")}
        </Button>
      }
      title={t("people.member.transferTitle", { name })}
      description={<p>{t("people.member.transferBody", { name })}</p>}
      action={transferOrgOwnership}
      initialState={transferState}
      fields={{ org, to: member }}
      confirmLabel={t("people.member.transferButton")}
      pendingLabel={t("people.member.transferring")}
      destructive
      done={(state) => state.status === "transferred"}
    />
  );
}

/** Takes the caller out of the organization. */
export function LeaveOrganization({ org }: { org: string }) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button type="button" variant="outline" size="sm" disabled={!hydrated}>
          {t("people.member.leaveButton")}
        </Button>
      }
      title={t("people.member.leaveTitle")}
      description={<p>{t("people.member.leaveBody")}</p>}
      action={leaveOrg}
      initialState={leaveState}
      fields={{ org }}
      confirmLabel={t("people.member.leaveButton")}
      pendingLabel={t("people.member.leaving")}
      destructive
      done={(state) => state.status !== "error"}
    />
  );
}
