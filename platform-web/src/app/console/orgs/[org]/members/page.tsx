import type { Metadata } from "next";

import { getSession } from "@/features/auth";
import {
  getOrg,
  lookupOrgMembers,
  lookupProjects,
  personNames,
  readPendingInvitations,
  slugFromGrn,
  type PendingInvitationList,
  type RefusableRead,
} from "@/features/orgs";
import { formatTime } from "@/lib/format-time";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { readAdminGate } from "../../../_components/admin-gate";
import { InactiveButton } from "../../../_components/inactive-button";
import {
  readMemberChoices,
  readTeamsOfMembers,
} from "../../../_components/member-choices";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import {
  SettingsEmpty,
  SettingsPage,
} from "../../../_components/settings/frame";
import { SettingsScreen } from "../../../_components/settings/screen";
import { CreateProjectDialog } from "../projects/_components/create-project-dialog";
import { InviteDialog } from "./_components/invite-dialog";
import { MailEveryone } from "./_components/mail-everyone";
import {
  MembersScreen,
  type Invitation,
  type Person,
} from "./_components/members-screen";
import { MembersTabs, type MembersTab } from "./_components/members-tabs";
import { ProjectList } from "./_components/project-list";
import { readProjectRows } from "./_components/read-project-rows";

/** Head metadata for the members route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("admin.members.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ invite?: string; tab?: string }>;
};

/**
 * The organization's members (ADR-0116): its people, and for whoever may
 * invite, the invitations still waiting; on the second tab, its projects.
 * Bots are Teams' to list. A list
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
  const base = orgHref(org, "members");
  const tabs = (current: MembersTab, members?: number, projects?: number) => (
    <MembersTabs
      label={t("prefs.members")}
      current={current}
      tabs={[
        {
          value: "members",
          label: t("prefs.members"),
          href: base,
          count: members,
        },
        {
          value: "projects",
          label: t("projects.title"),
          href: `${base}?tab=projects`,
          count: projects,
        },
      ]}
    />
  );

  // Any member may look at the projects, so this tab stands before the
  // gate the list of people is behind.
  if (query.tab === "projects") {
    const [organization, projects, people, permissions] = await Promise.all([
      getOrg(org),
      lookupProjects(org),
      lookupOrgMembers(org),
      checkPermissions(org, { project: { action: "iam:project.create" } }),
    ]);
    const known = people.status === "ok" ? people.data : undefined;
    const list = () => {
      if (
        organization.status === "unreachable" ||
        projects.status === "unreachable"
      ) {
        return <ApiUnreachable subject={t("projects.subject")} />;
      }
      if (projects.status === "forbidden") {
        return <RefusedRead subject={t("projects.subject")} />;
      }
      if (projects.data.length === 0) {
        return <SettingsEmpty>{t("projects.empty")}</SettingsEmpty>;
      }
      return null;
    };
    const rows =
      list() === null && projects.status === "ok"
        ? await readProjectRows(
            org,
            projects.data,
            known,
            t("admin.members.noName"),
          )
        : undefined;
    return (
      <SettingsScreen>
        <SettingsPage
          title={t("prefs.members")}
          action={
            permissions.get("project") !== "denied" && (
              <CreateProjectDialog org={org} />
            )
          }
        >
          {tabs(
            "projects",
            known?.length,
            projects.status === "ok" ? projects.data.length : undefined,
          )}
          {rows ? <ProjectList rows={rows} /> : list()}
        </SettingsPage>
      </SettingsScreen>
    );
  }

  const projects = await lookupProjects(org);
  const projectCount =
    projects.status === "ok" ? projects.data.length : undefined;
  const unread = (failure: string, unreachable = false) => (
    <SettingsScreen>
      <MembersScreen
        tabs={tabs("members", undefined, projectCount)}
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
          tabs={tabs("members", undefined, projectCount)}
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
        tabs={tabs("members", persons.length, projectCount)}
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
        teamsUnread={!!teamsOf.unread}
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
