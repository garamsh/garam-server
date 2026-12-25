"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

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

import { sendSuspension } from "../../../../../_components/suspension";
import { ActionDialog } from "../../../../../_components/action-dialog";
import { roleLabel, type OrgRole } from "../../../../../_components/role-label";
import {
  useUndo,
  type UndoResult,
} from "../../../../../_components/undo-toast";

const updateState: UpdateOrgMemberState = { status: "idle" };
const removeState: RemoveOrgMemberState = { status: "idle" };
const transferState: TransferOrgOwnershipState = { status: "idle" };
const leaveState: LeaveOrgState = { status: "idle" };

const formOf = (fields: Record<string, string>): FormData => {
  const data = new FormData();
  for (const [key, value] of Object.entries(fields)) data.set(key, value);
  return data;
};

/**
 * Changes the member to one other role. The change is sent at once
 * and its toast offers Undo, which sends the role the member had.
 */
export function ChangeRole({
  org,
  member,
  name,
  role,
  from,
}: {
  org: string;
  member: string;
  name: string;
  role: OrgRole;
  from: OrgRole;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const router = useRouter();
  const { sendNow } = useUndo();
  const [busy, setBusy] = useState(false);
  const label = roleLabel(t, role).toLowerCase();
  const send = async (to: OrgRole): Promise<UndoResult> => {
    const state = await updateOrgMember(
      updateState,
      formOf({ org, member, role: to }),
    );
    return state.status === "updated"
      ? { ok: true }
      : { ok: false, message: state.status === "error" ? state.message : "" };
  };
  return (
    <Button
      type="button"
      variant="outline"
      disabled={!hydrated || busy}
      onClick={() => {
        setBusy(true);
        sendNow({
          message: t("undo.roleChanging", { name, role: label }),
          done: t("undo.roleChanged", { name, role: label }),
          failed: t("undo.roleFailed", { name }),
          commit: () => send(role),
          undo: () => send(from),
          onUndo: () => router.refresh(),
          onSettled: () => {
            setBusy(false);
            router.refresh();
          },
        });
      }}
    >
      {t("shared.makeRole", { role: label })}
    </Button>
  );
}

/**
 * Suspends the member, or resumes them: sent at once, and its toast
 * offers Undo, which sends the other (ADR-0366).
 */
export function SuspendMember({
  org,
  member,
  name,
  suspended,
}: {
  org: string;
  member: string;
  name: string;
  suspended: boolean;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const router = useRouter();
  const { sendNow } = useUndo();
  const [busy, setBusy] = useState(false);
  const act = suspended ? "resume" : "suspend";
  const back = suspended ? "suspend" : "resume";
  return (
    <Button
      type="button"
      variant="outline"
      disabled={!hydrated || busy}
      onClick={() => {
        setBusy(true);
        sendNow({
          message: t(act === "suspend" ? "undo.suspending" : "undo.resuming", {
            name,
          }),
          done: t(act === "suspend" ? "undo.suspended" : "undo.resumed", {
            name,
          }),
          failed: t(
            act === "suspend" ? "undo.suspendFailed" : "undo.resumeFailed",
            { name },
          ),
          commit: () => sendSuspension(org, member, act),
          undo: () => sendSuspension(org, member, back),
          onUndo: () => router.refresh(),
          onSettled: () => {
            setBusy(false);
            router.refresh();
          },
        });
      }}
    >
      {t(
        act === "suspend"
          ? "people.member.suspendButton"
          : "people.member.resumeButton",
      )}
    </Button>
  );
}

/**
 * Removes the member from the organization and its teams and projects,
 * once the notice has stood its time unless taken back: a removed member
 * cannot be put back as they were, so nothing is sent before then.
 */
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
  const router = useRouter();
  const { defer } = useUndo();
  const [waiting, setWaiting] = useState(false);
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={!hydrated || waiting}
      aria-label={t("people.member.removeAria", { name })}
      onClick={() => {
        setWaiting(true);
        defer({
          message: t("undo.removing", { name }),
          done: t("undo.removed", { name }),
          failed: t("undo.removeFailed", { name }),
          commit: async () => {
            const state = await removeOrgMember(
              removeState,
              formOf({ org, member }),
            );
            return state.status === "removed"
              ? { ok: true }
              : {
                  ok: false,
                  message: state.status === "error" ? state.message : "",
                };
          },
          leaveWith: {
            path: `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(member)}`,
          },
          onUndo: () => setWaiting(false),
          onSettled: (result) => {
            setWaiting(false);
            if (result.ok) router.push(`/console/orgs/${org}/members`);
          },
        });
      }}
    >
      {t("people.member.removeButton")}
    </Button>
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

/**
 * Takes the caller out of the organization. The only owner cannot
 * leave, so the button is off and the note says what to do first,
 * instead of a dialog that ends in a refusal.
 */
export function LeaveOrganization({
  org,
  onlyOwner = false,
}: {
  org: string;
  onlyOwner?: boolean;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  if (onlyOwner) {
    return (
      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="outline" size="sm" disabled>
          {t("people.member.leaveButton")}
        </Button>
        <span className="text-sm text-muted-foreground">
          {t("people.member.onlyOwner")}
        </span>
      </div>
    );
  }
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
