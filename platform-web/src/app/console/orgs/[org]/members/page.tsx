import type { Metadata } from "next";

import { getSession } from "@/features/auth";
import {
  getOrg,
  lookupOrgMembers,
  personNames,
  readPendingInvitations,
  slugFromGrn,
  type PendingInvitationList,
  type RefusableRead,
} from "@/features/orgs";
import { formatTime } from "@/lib/format-time";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { readAdminGate } from "../../../_components/admin-gate";
import { InactiveButton } from "../../../_components/inactive-button";
import {
  readMemberChoices,
  readTeamsOfMembers,
} from "../../../_components/member-choices";
import { orgHref } from "../../../_components/navigation";
import { SettingsScreen } from "../../../_components/settings/screen";
import { InviteDialog } from "./_components/invite-dialog";
import { MailEveryone } from "./_components/mail-everyone";
import {
  MembersScreen,
  type Invitation,
  type Person,
} from "./_components/members-screen";

/** Head metadata for the members route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("admin.members.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ team?: string; invite?: string; role?: string }>;
};

/**
 * The organization's members (ADR-0116): its people, and for whoever may
 * invite, the invitations still waiting. Bots are Teams' to list. A list
 * garam refused is said, never shown as empty.
 * The organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011).
 */
export default async function MembersPage({ params, searchParams }: Params) {
  const locale = await readLocale();
  const t = translator(locale);
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const subject = t("admin.members.subject.members");
  const refused = t("shared.cannotView", { subject });
  const unanswered = t("shared.apiUnreachableBody", { subject });
  const unread = (failure: string, unreachable = false) => (
    <SettingsScreen>
      <MembersScreen
        org={org}
        teams={[]}
        failure={failure}
        unreachable={unreachable}
      />
    </SettingsScreen>
  );

  const gate = await readAdminGate(org);
  if (gate !== "admin") {
    return gate === "unreachable" ? unread(unanswered, true) : unread(refused);
  }
  const [organization, people, choices] = await Promise.all([
    getOrg(org),
    lookupOrgMembers(org),
    readMemberChoices(org, undefined, {
      invite: { action: "iam:org.invite" },
      owner: { action: "iam:org.delete" },
    }),
  ]);
  const mayInvite = choices.may.get("invite") !== "denied";
  const [pending, session] = await Promise.all([
    mayInvite ? readPendingInvitations(org) : null,
    getSession(),
  ]);
  const self = session.status === "signed-in" ? session.user.grn : null;
  // What is above a member is a role's to give and touch, never a
  // permit's (ADR-0436), so it is read off the caller's own role.
  const administers =
    people.status === "ok" &&
    people.data.some(
      (person) => person.userGrn === self && person.role !== "member",
    );

  const actions = (
    <div className="flex items-center gap-2">
      {/* Alone, there is no one to mail. */}
      {!(people.status === "ok" && people.data.length < 2) && (
        <MailEveryone org={org} />
      )}
      {mayInvite ? (
        <InviteDialog
          org={org}
          defaultOpen={query.invite !== undefined}
          mails={pending?.status === "ok" && pending.data.mails}
          admins={administers}
        />
      ) : (
        <InactiveButton
          variant="outline"
          reason={t("admin.members.inviteReason")}
        >
          {t("admin.members.invite")}
        </InactiveButton>
      )}
    </div>
  );

  if (organization.status === "unreachable" || people.status !== "ok") {
    const unreachable =
      organization.status === "unreachable" || people.status === "unreachable";
    return (
      <SettingsScreen>
        <MembersScreen
          org={org}
          teams={[]}
          invite={actions}
          invitationsFailure={invitationsFailure(pending, t)}
          failure={unreachable ? unanswered : refused}
          unreachable={unreachable}
        />
      </SettingsScreen>
    );
  }

  const mayOwn = administers && choices.may.get("owner") !== "denied";
  const teamsOf = await readTeamsOfMembers(org, choices.teams);
  const addable = new Set(choices.teamChoices.map((team) => team.value));
  const persons: Person[] = people.data.map((person) => {
    // Who may touch an owner, or make one, is an owner's alone
    // (ADR-0241); an admin changes members and admins.
    const may =
      (person.role === "owner"
        ? mayOwn
        : mayInvite && (person.role === "member" || administers)) &&
      person.userGrn !== self;
    return {
      grn: person.userGrn,
      name: person.nickname ?? t("admin.members.noName"),
      you: person.userGrn === self,
      href: orgHref(org, `people/${slugFromGrn(person.userGrn)}`),
      teams: teamsOf.byMember.get(person.userGrn) ?? [],
      role: person.role,
      roleOptions: may
        ? (["member", "admin", "owner"] as const).filter(
            (role) =>
              role !== person.role &&
              (role !== "owner" || mayOwn) &&
              (role !== "admin" || administers),
          )
        : [],
      suspended: person.suspendedAt !== undefined,
      suspendable: may,
      removable: may,
    };
  });

  const nameOf = personNames(t, people);
  const when = (value: string) => formatTime(value, { locale });
  const invitations: Invitation[] | undefined =
    pending?.status === "ok"
      ? pending.data.invitations.map((invitation) => {
          const sent = when(invitation.createdAt);
          return {
            id: invitation.id,
            title: t(`settings.invitation.${invitation.role}`),
            detail: t("settings.invitation.row", {
              by: nameOf(invitation.createdByGrn),
              sent: sent?.relative ?? t("shared.unknownTime"),
              expires:
                when(invitation.expiresAt)?.relative ?? t("shared.unknownTime"),
            }),
            revokeLabel: t("settings.invitation.revoke", {
              sent: sent?.absolute ?? t("shared.unknownTime"),
            }),
          };
        })
      : undefined;

  return (
    <SettingsScreen>
      <MembersScreen
        org={org}
        people={persons}
        teams={choices.teams.map((team) => ({
          ...team,
          addable: addable.has(team.value),
        }))}
        invite={actions}
        invitations={invitations}
        invitationsFailure={invitationsFailure(pending, t)}
        failure={teamsOf.unread ? t("settings.members.teamsUnread") : undefined}
        // Teams that were not all read would hide people the filter owes.
        initialTeam={teamsOf.unread ? undefined : query.team}
        initialRole={query.role}
      />
    </SettingsScreen>
  );
}

/** What stands for the invitations garam refused or never answered. */
function invitationsFailure(
  pending: RefusableRead<PendingInvitationList> | null,
  t: ReturnType<typeof translator>,
): string | undefined {
  if (pending === null || pending.status === "ok") return undefined;
  const subject = t("admin.members.subject.pending");
  return t(
    pending.status === "unreachable"
      ? "shared.apiUnreachableBody"
      : "shared.cannotView",
    { subject },
  );
}
