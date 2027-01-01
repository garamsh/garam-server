import Link from "next/link";
import { redirect } from "next/navigation";

import { Button } from "@garam/design/ui/button";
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
import { CONSOLE_METADATA } from "@/lib/console-metadata";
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
import { roleLabel } from "../../../_components/role-label";
import { SettingsEmpty } from "../../../_components/settings/frame";
import { SettingsScreen } from "../../../_components/settings/screen";
import { CreateProjectDialog } from "../projects/_components/create-project-dialog";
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
export const metadata = CONSOLE_METADATA;

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ invite?: string; tab?: string }>;
};

/**
 * The organization's members (ADR-0116): its people, on a tab of their
 * own for whoever may invite the invitations still waiting, and its
 * projects.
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
  // `?invite` asks for the form an invitation is made on.
  if (query.invite !== undefined) redirect(`${base}/add`);
  // The invitations are a tab of whoever may invite.
  const tabs = (
    current: MembersTab,
    counts: {
      members?: number;
      invitations?: number;
      projects?: number;
    },
    mayInvite: boolean,
  ) => (
    <MembersTabs
      label={t("prefs.members")}
      current={current}
      tabs={[
        {
          value: "members",
          label: t("prefs.members"),
          href: base,
          count: counts.members,
        },
        ...(mayInvite
          ? [
              {
                value: "invitations" as const,
                label: t("console.memberList.invitations"),
                href: `${base}?tab=invitations`,
                count: counts.invitations,
              },
            ]
          : []),
        {
          value: "projects",
          label: t("projects.title"),
          href: `${base}?tab=projects`,
          count: counts.projects,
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
      checkPermissions(org, {
        project: { action: "iam:project.create" },
        invite: { action: "iam:org.invitation-manage" },
      }),
    ]);
    const mayInvite = permissions.get("invite") !== "denied";
    const pending = mayInvite ? await readPendingInvitations(org) : null;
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
        <section
          aria-label={t("prefs.members")}
          data-wide=""
          className="flex w-full flex-col gap-8"
        >
          <div data-page-head="" className="flex items-center gap-3">
            <h1 className="screen-title">{t("prefs.members")}</h1>
            {permissions.get("project") !== "denied" && (
              <div className="ml-auto">
                <CreateProjectDialog org={org} />
              </div>
            )}
          </div>
          {tabs(
            "projects",
            {
              members: known?.length,
              invitations: countOf(pending),
              projects:
                projects.status === "ok" ? projects.data.length : undefined,
            },
            mayInvite,
          )}
          {rows ? <ProjectList rows={rows} /> : list()}
        </section>
      </SettingsScreen>
    );
  }

  const view = query.tab === "invitations" ? "invitations" : "members";
  const projects = await lookupProjects(org);
  const projectCount =
    projects.status === "ok" ? projects.data.length : undefined;
  const unread = (failure: string, unreachable = false) => (
    <SettingsScreen>
      <MembersScreen
        view={view}
        tabs={tabs(view, { projects: projectCount }, view === "invitations")}
        org={org}
        teams={[]}
        invitationsFailure={failure}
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
      invite: { action: "iam:org.invitation-manage" },
      owner: { action: "iam:org.delete" },
      bot: { action: "iam:bot.create" },
    }),
  ]);
  const mayInvite = choices.may.get("invite") !== "denied";
  const mayAdd = mayInvite || choices.may.get("bot") !== "denied";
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
      {mayAdd ? (
        <Button asChild>
          <Link href={mayInvite ? `${base}/add` : `${base}/add?kind=bot`}>
            {t("addMember.title")}
          </Link>
        </Button>
      ) : (
        <InactiveButton
          variant="default"
          reason={t("admin.members.inviteReason")}
        >
          {t("addMember.title")}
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
          view={view}
          tabs={tabs(
            view,
            { invitations: countOf(pending), projects: projectCount },
            mayInvite,
          )}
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

  const day = new Intl.DateTimeFormat(locale, {
    year: "numeric",
    month: "short",
    day: "numeric",
  });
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
      joined: day.format(new Date(person.since)),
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
      ? pending.data.invitations.map((invitation) => ({
          id: invitation.id,
          role: roleLabel(t, invitation.role),
          by: nameOf(invitation.createdByGrn),
          sent: when(invitation.createdAt)?.relative ?? t("shared.unknownTime"),
          expires:
            when(invitation.expiresAt)?.relative ?? t("shared.unknownTime"),
          revokeLabel: t("settings.invitation.revoke", {
            sent:
              when(invitation.createdAt)?.absolute ?? t("shared.unknownTime"),
          }),
        }))
      : undefined;

  return (
    <SettingsScreen>
      <MembersScreen
        view={view}
        tabs={tabs(
          view,
          {
            members: persons.length,
            invitations: countOf(pending),
            projects: projectCount,
          },
          mayInvite,
        )}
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

/** How many invitations wait, where they were read. */
function countOf(
  pending: RefusableRead<PendingInvitationList> | null,
): number | undefined {
  return pending?.status === "ok" ? pending.data.invitations.length : undefined;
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
