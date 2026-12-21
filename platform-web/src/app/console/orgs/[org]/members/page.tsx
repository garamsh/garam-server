import { UserRound } from "lucide-react";
import type { Metadata } from "next";

import { getSession } from "@/features/auth";
import {
  getOrg,
  lookupBotRegistrations,
  lookupLastActive,
  lookupOrgMembers,
  readPendingInvitations,
  slugFromGrn,
  type PendingInvitationList,
  type RefusableRead,
} from "@/features/orgs";

import { readAdminGate } from "../../../_components/admin-gate";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { EmptyState } from "../../../_components/empty-state";
import { InactiveButton } from "../../../_components/inactive-button";
import {
  readMemberChoices,
  readTeamsOfMembers,
} from "../../../_components/member-choices";
import { MemberList, type MemberRow } from "../../../_components/member-list";
import { orgHref } from "../../../_components/navigation";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { roleLabel } from "../../../_components/role-label";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { InviteDialog } from "./_components/invite-dialog";
import { KindChips, kindOf, type MemberKind } from "./_components/kind-chips";

/** Head metadata for the members route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("admin.members.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{
    team?: string;
    invite?: string;
    kind?: string;
    role?: string;
  }>;
};

/**
 * What stands in for the invitations when garam refused the read or never
 * answered it: said, not left out. A read that answered shows as rows.
 */
function PendingNotice({
  pending,
  t,
}: {
  pending: RefusableRead<PendingInvitationList>;
  t: Translate;
}) {
  const subject = t("admin.members.subject.pending");
  if (pending.status === "unreachable") {
    return <ApiUnreachable subject={subject} />;
  }
  if (pending.status === "forbidden") return <RefusedRead subject={subject} />;
  return null;
}

/**
 * The organization's members (ADR-0116), filtered by team, added to a
 * team several at once, offered only for the teams the server does not
 * deny. Inviting is the page's one
 * primary action, and whoever may invite sees the invitations still
 * pending and revokes one. A list garam refused is said, never shown as
 * empty.
 * The organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011).
 */
export default async function MembersPage({ params, searchParams }: Params) {
  const t = translator(await readLocale());
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const title = t("admin.members.title");
  const subject = t("admin.members.subject.members");
  const gate = await readAdminGate(org);
  if (gate !== "admin") {
    return (
      <ListPage title={title}>
        {gate === "unreachable" ? (
          <ApiUnreachable subject={subject} />
        ) : (
          <RefusedRead subject={subject} />
        )}
      </ListPage>
    );
  }
  const [organization, people, choices] = await Promise.all([
    getOrg(org),
    lookupOrgMembers(org),
    readMemberChoices(org, query.team, {
      invite: { action: "iam:org.invite" },
      owner: { action: "iam:org.delete" },
    }),
  ]);

  const pending =
    choices.may.get("invite") === "denied"
      ? null
      : await readPendingInvitations(org);

  const invite =
    choices.may.get("invite") === "denied" ? (
      <InactiveButton
        variant="default"
        reason={t("admin.members.inviteReason")}
      >
        {t("admin.members.invite")}
      </InactiveButton>
    ) : (
      <InviteDialog
        org={org}
        defaultOpen={query.invite !== undefined}
        mails={pending?.status === "ok" && pending.data.mails}
      />
    );

  const pendingPart = pending && <PendingNotice pending={pending} t={t} />;

  if (
    organization.status === "unreachable" ||
    people.status === "unreachable"
  ) {
    return (
      <ListPage title={title} primaryAction={invite}>
        <ApiUnreachable subject={subject} />
      </ListPage>
    );
  }
  if (people.status === "forbidden") {
    return (
      <ListPage title={title} primaryAction={invite}>
        <RefusedRead subject={subject} />
        {pendingPart}
      </ListPage>
    );
  }

  const kind = kindOf(query.kind);
  const session = await getSession();
  const self = session.status === "signed-in" ? session.user.grn : null;
  const mayInvite = choices.may.get("invite") !== "denied";
  const mayOwn = choices.may.get("owner") !== "denied";
  const [bots, active, teamsOf] = await Promise.all([
    lookupBotRegistrations(org),
    lookupLastActive(org),
    readTeamsOfMembers(org, choices.teams),
  ]);
  const lastActive = (grn: string) =>
    (active.status === "ok" && active.data.get(grn)) || null;
  const botRows: MemberRow[] =
    bots.status === "ok"
      ? bots.data
          .filter((bot) => bot.state === "active")
          .map((bot) => {
            const identifier = slugFromGrn(bot.grn);
            return {
              kind: "agent",
              grn: bot.grn,
              identifier,
              name: bot.name,
              href: orgHref(org, `registered-bots/${identifier}`),
              status: {
                tone: "ok",
                label: t("registeredBots.state.active"),
              },
              detail: null,
              runsOn: null,
              lastSeen: lastActive(bot.grn),
              teams: teamsOf.byMember.get(bot.grn) ?? [],
              source: t("console.memberList.madeBy", { name: bot.owner.name }),
            };
          })
      : [];
  const nameOf = (grn: string) =>
    people.data.find((member) => member.userGrn === grn)?.nickname ??
    slugFromGrn(grn);
  const peopleRows: MemberRow[] = people.data.map((person) => {
    const identifier = slugFromGrn(person.userGrn);
    // Who may touch an owner, or make one, is an owner's alone
    // (ADR-0241); an admin changes members and admins.
    const may = person.role === "owner" ? mayOwn : mayInvite;
    return {
      kind: "person",
      grn: person.userGrn,
      identifier,
      name: person.nickname ?? t("admin.members.noName"),
      href: orgHref(org, `people/${identifier}`),
      status: { tone: "neutral", label: roleLabel(t, person.role) },
      detail: null,
      runsOn: null,
      lastSeen: lastActive(person.userGrn),
      teams: teamsOf.byMember.get(person.userGrn) ?? [],
      source: person.invitedBy
        ? t("admin.members.invitedByName", { name: nameOf(person.invitedBy) })
        : null,
      suspended: person.suspendedAt !== undefined,
      suspendable: may && person.userGrn !== self,
      role: person.role,
      roleOptions:
        may && person.userGrn !== self
          ? (["member", "admin", "owner"] as const).filter(
              (role) => role !== person.role && (role !== "owner" || mayOwn),
            )
          : [],
      removable: may && person.userGrn !== self,
    };
  });
  const invitationRows: MemberRow[] =
    pending?.status === "ok"
      ? pending.data.invitations.map((invitation) => ({
          kind: "invitation",
          grn: `invitation:${invitation.id}`,
          identifier: invitation.id,
          name: t("admin.members.invitation"),
          href: "",
          status: { tone: "neutral", label: roleLabel(t, invitation.role) },
          detail: null,
          runsOn: null,
          lastSeen: null,
          teams: [],
          source: t("admin.members.invitedByName", {
            name: nameOf(invitation.createdByGrn),
          }),
          role: invitation.role,
          invitationId: invitation.id,
          cancellable: mayInvite,
        }))
      : [];
  const inKind = (row: MemberRow) =>
    kind === "all" ||
    (kind === "people" && row.kind === "person") ||
    (kind === "bots" && row.kind === "agent") ||
    (kind === "invited" && row.kind === "invitation");
  const rows = [...peopleRows, ...botRows, ...invitationRows].filter(
    (row) =>
      inKind(row) &&
      (choices.inTeam === null || choices.inTeam.has(row.grn)) &&
      (!query.role || (row.kind !== "agent" && row.role === query.role)),
  );
  const invited = pending?.status === "ok" ? invitationRows.length : null;
  const chips = [
    {
      kind: "all",
      label: t("admin.members.chipAll"),
      count: peopleRows.length + botRows.length,
    },
    {
      kind: "people",
      label: t("admin.members.chipPeople"),
      count: peopleRows.length,
    },
    { kind: "bots", label: t("admin.members.chipBots"), count: botRows.length },
    { kind: "invited", label: t("admin.members.chipInvited"), count: invited },
  ] satisfies { kind: MemberKind; label: string; count: number | null }[];

  return (
    <ListPage title={title} primaryAction={invite}>
      {choices.teamUnread && (
        <RefusedRead subject={t("admin.members.subject.group")}>
          {t("admin.members.groupFilterOff")}
        </RefusedRead>
      )}
      <KindChips
        label={t("admin.members.chips")}
        chosen={kind}
        chips={chips}
        keep={{ team: query.team ?? "", role: query.role ?? "" }}
      />
      <MemberList
        org={org}
        kind="mixed"
        rows={rows}
        filters={{
          team: query.team ?? "",
          runs: "",
          teams: choices.teams,
          runsOn: null,
          role: query.role ?? "",
          roles: (["owner", "admin", "member"] as const).map((role) => ({
            value: role,
            label: roleLabel(t, role),
          })),
          kind: query.kind ?? "",
        }}
        teamChoices={choices.teamChoices}
        empty={<EmptyState icon={UserRound} title={t("admin.members.none")} />}
      />
      {(kind === "all" || kind === "invited") && pendingPart}
    </ListPage>
  );
}
