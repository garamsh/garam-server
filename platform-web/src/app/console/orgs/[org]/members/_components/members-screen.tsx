"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";

import {
  ANY,
  MembersSettings,
  PendingInvitations,
  type MemberRow,
} from "@garam/design/settings/members.tsx";
import {
  addMembersToTeam,
  removeOrgMember,
  revokeInvitation,
  updateOrgMember,
  type AddMembersToTeamState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../_components/action-dialog";
import { ChoiceField } from "../../../../_components/choice-field";
import { useAddressValue, writeAddress } from "@/hooks/use-address";
import { roleLabel, type OrgRole } from "../../../../_components/role-label";
import { sendSuspension } from "../../../../_components/suspension";
import { useUndo, type UndoResult } from "../../../../_components/undo-toast";

/** One person as the list shows them, decided on the server. */
export type Person = {
  grn: string;
  name: string;
  you: boolean;
  /** Where the person's own page is. */
  href: string;
  teams: readonly { value: string; label: string }[];
  role: OrgRole;
  /** The other roles the caller may give them; none leaves theirs fixed. */
  roleOptions: readonly OrgRole[];
  /** Whether the person's access is set aside (ADR-0366). */
  suspended: boolean;
  suspendable: boolean;
  removable: boolean;
};

/** An invitation nobody has used, worded on the server. */
export type Invitation = {
  id: string;
  title: string;
  detail: string;
  revokeLabel: string;
};

const sendOf = (fields: Record<string, string>) => {
  const data = new FormData();
  for (const [key, value] of Object.entries(fields)) data.set(key, value);
  return data;
};

const answer = (
  state: { status: string; message?: string },
  done: string,
): UndoResult =>
  state.status === done
    ? { ok: true }
    : { ok: false, message: state.message ?? "" };

const ROLES = ["owner", "admin", "member"] as const;

/**
 * The organization's members as the console draws them (ADR-0116): each
 * person's role, what may be done to them, and the invitations still
 * waiting. A role change and a suspension are sent at once and offer
 * Undo; a removal and a cancelled invitation wait out the undo time,
 * since nothing could put them back.
 */
export function MembersScreen({
  org,
  people,
  teams,
  invite,
  invitations,
  invitationsFailure,
  failure,
  unreachable = false,
  teamsUnread = false,
  tabs,
}: {
  org: string;
  /** Absent where they were not read. */
  people?: readonly Person[];
  /** The teams, and whether the caller may add people to each. */
  teams: readonly { value: string; label: string; addable: boolean }[];
  invite?: React.ReactNode;
  /** Absent where the caller may not invite. */
  invitations?: readonly Invitation[];
  invitationsFailure?: string;
  failure?: string;
  /** The read got no answer, so it is worth asking again. */
  unreachable?: boolean;
  /** Some team was not read, so none narrows the list. */
  teamsUnread?: boolean;
  /** The screen's tabs, which then say the counts. */
  tabs?: React.ReactNode;
}) {
  const t = useTranslator();
  const router = useRouter();
  const { sendNow, defer } = useUndo();
  // The filters are kept in the address, adding no step to go back
  // through.
  const askedTeam = useAddressValue("team");
  const askedRole = useAddressValue("role");
  // A value that is none of the choices narrows nothing.
  const team =
    !teamsUnread && teams.some((one) => one.value === askedTeam)
      ? askedTeam!
      : ANY;
  const role = ROLES.some((one) => one === askedRole) ? askedRole! : ANY;
  const setTeam = (next: string) =>
    writeAddress({ team: next === ANY ? null : next }, "replace");
  const setRole = (next: string) =>
    writeAddress({ role: next === ANY ? null : next }, "replace");
  // The roles sent and not yet read back. One holds only while the read
  // still shows the role it left.
  const [sent, setSent] = useState<
    Record<string, { from: OrgRole; to: OrgRole }>
  >({});
  // The invitations whose cancel waits out the undo time.
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set());
  // The person the team dialog is open for.
  const [adding, setAdding] = useState<Person>();

  const forget = (grn: string) =>
    setSent((all) => {
      const next = { ...all };
      delete next[grn];
      return next;
    });
  const hide = (id: string, hide: boolean) =>
    setHidden((all) => {
      const next = new Set(all);
      if (hide) next.add(id);
      else next.delete(id);
      return next;
    });

  function changeRole(person: Person, to: OrgRole) {
    const from = person.role;
    const send = async (next: OrgRole) =>
      answer(
        await updateOrgMember(
          { status: "idle" },
          sendOf({ org, member: person.grn, role: next }),
        ),
        "updated",
      );
    setSent((all) => ({ ...all, [person.grn]: { from, to } }));
    const label = roleLabel(t, to).toLowerCase();
    sendNow({
      message: t("undo.roleChanging", { name: person.name, role: label }),
      done: t("undo.roleChanged", { name: person.name, role: label }),
      failed: t("undo.roleFailed", { name: person.name }),
      commit: () => send(to),
      undo: () => send(from),
      onUndo: () => {
        forget(person.grn);
        router.refresh();
      },
      onSettled: (result) => {
        if (!result.ok) forget(person.grn);
        router.refresh();
      },
    });
  }

  function suspend(person: Person) {
    const act = person.suspended ? "resume" : "suspend";
    const back = person.suspended ? "suspend" : "resume";
    const { name } = person;
    sendNow({
      message: t(act === "suspend" ? "undo.suspending" : "undo.resuming", {
        name,
      }),
      done: t(act === "suspend" ? "undo.suspended" : "undo.resumed", { name }),
      failed: t(
        act === "suspend" ? "undo.suspendFailed" : "undo.resumeFailed",
        { name },
      ),
      commit: () => sendSuspension(org, person.grn, act),
      undo: () => sendSuspension(org, person.grn, back),
      onUndo: () => router.refresh(),
      onSettled: () => router.refresh(),
    });
  }

  function remove(person: Person) {
    const { name } = person;
    defer({
      message: t("undo.removing", { name }),
      done: t("undo.removed", { name }),
      failed: t("undo.removeFailed", { name }),
      commit: async () =>
        answer(
          await removeOrgMember(
            { status: "idle" },
            sendOf({ org, member: person.grn }),
          ),
          "removed",
        ),
      leaveWith: {
        path: `/orgs/${encodeURIComponent(org)}/members/${encodeURIComponent(person.grn)}`,
      },
      onSettled: () => router.refresh(),
    });
  }

  function revoke(id: string) {
    hide(id, true);
    defer({
      message: t("undo.cancelling"),
      done: t("undo.cancelled"),
      failed: t("undo.cancelFailed"),
      commit: async () =>
        answer(
          await revokeInvitation(
            { status: "idle" },
            sendOf({ org, invitation: id }),
          ),
          "revoked",
        ),
      leaveWith: {
        path: `/orgs/${encodeURIComponent(org)}/invitations/${encodeURIComponent(id)}`,
      },
      onUndo: () => hide(id, false),
      onSettled: (result) => {
        if (!result.ok) hide(id, false);
        router.refresh();
      },
    });
  }

  const addable = teams.filter((each) => each.addable);
  const roles = ROLES.map((value) => ({
    value,
    label: roleLabel(t, value),
  }));
  const rows: MemberRow[] | undefined = people?.map((person) => {
    const change = sent[person.grn];
    const held = change?.from === person.role ? change.to : person.role;
    const options = [
      person.role,
      ...person.roleOptions.filter((each) => each !== person.role),
    ];
    return {
      id: person.grn,
      name: person.name,
      you: person.you,
      // A suspension is said where the row's detail line says things,
      // under no value a team filter can ask for.
      teams: person.suspended
        ? [
            { value: "", label: t("console.memberList.suspendedChip") },
            ...person.teams,
          ]
        : person.teams,
      role: held,
      ...(person.roleOptions.length > 0 && {
        choices: options.map((value) => ({
          value,
          label: roleLabel(t, value),
        })),
        chooseRole: (next: string) => changeRole(person, next as OrgRole),
      }),
      actions: [
        {
          key: "open",
          label: t("console.memberList.open"),
          run: () => router.push(person.href),
        },
        ...(addable.length > 0
          ? [
              {
                key: "team",
                label: t("console.memberList.addToGroupItem"),
                run: () => setAdding(person),
              },
            ]
          : []),
        ...(person.suspendable
          ? [
              {
                key: "suspend",
                label: t(
                  person.suspended
                    ? "console.memberList.resumeItem"
                    : "console.memberList.suspendItem",
                ),
                run: () => suspend(person),
              },
            ]
          : []),
        ...(person.removable
          ? [
              {
                key: "remove",
                label: t("console.memberList.removeItem"),
                destructive: true,
                run: () => remove(person),
              },
            ]
          : []),
      ],
    };
  });

  return (
    <>
      <MembersSettings
        members={rows}
        roles={roles}
        teams={teams}
        team={team}
        chooseTeam={setTeam}
        role={role}
        chooseRole={setRole}
        invite={invite}
        tabs={tabs}
        failure={failure}
        retry={unreachable ? () => router.refresh() : undefined}
        invitations={
          <PendingInvitations
            invitations={invitations?.filter((each) => !hidden.has(each.id))}
            failure={invitationsFailure}
            revoke={revoke}
          />
        }
      />
      <ActionDialog<AddMembersToTeamState>
        open={adding !== undefined}
        onOpenChange={(open) => !open && setAdding(undefined)}
        title={t("console.memberList.addToGroupTitle", {
          who: adding?.name ?? "",
        })}
        description={<p>{t("console.memberList.addToGroupBody")}</p>}
        action={addMembersToTeam}
        initialState={{ status: "idle" }}
        fields={{ org, member: adding?.grn ?? "" }}
        confirmLabel={t("console.memberList.addToGroup")}
        pendingLabel={t("console.membership.adding")}
        done={(state) => state.status === "done" && state.refused.length === 0}
        outcome={(state) =>
          state.status === "done" ? t("console.memberList.addedOne") : null
        }
      >
        {(state) => (
          <>
            <ChoiceField
              name="group"
              label={t("console.memberList.group")}
              placeholder={t("console.memberList.chooseA", {
                name: t("console.memberList.group"),
              })}
              choices={addable}
            />
            {state.status === "done" &&
              state.refused.map((entry) => (
                <p key={entry.member} role="alert" className="text-danger">
                  {entry.message}
                </p>
              ))}
          </>
        )}
      </ActionDialog>
    </>
  );
}
