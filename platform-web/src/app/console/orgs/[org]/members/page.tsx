import { UserRound } from "lucide-react";
import type { Metadata } from "next";

import {
  getOrg,
  lookupOrgMembers,
  readPendingInvitations,
  slugFromGrn,
  type Member,
  type PendingInvitationList,
  type RefusableRead,
} from "@/features/orgs";

import { readAdminGate } from "../../../_components/admin-gate";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { EmptyState } from "../../../_components/empty-state";
import { InactiveButton } from "../../../_components/inactive-button";
import { readMemberChoices } from "../../../_components/member-choices";
import { MemberList, type MemberRow } from "../../../_components/member-list";
import { orgHref } from "../../../_components/navigation";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { roleLabel } from "../../../_components/role-label";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { InviteDialog } from "./_components/invite-dialog";
import { PendingInvitations } from "./_components/pending-invitations";

/** Head metadata for the members route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("admin.members.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ team?: string; invite?: string }>;
};

/**
 * The invitations still pending, each inviter named from the people
 * read where it holds them. A read garam refused or never answered is
 * said, not left out.
 */
function PendingPart({
  org,
  pending,
  people,
  t,
}: {
  org: string;
  pending: RefusableRead<PendingInvitationList>;
  people: RefusableRead<Member[]>;
  t: Translate;
}) {
  const subject = t("admin.members.subject.pending");
  if (pending.status === "unreachable") {
    return <ApiUnreachable subject={subject} />;
  }
  if (pending.status === "forbidden") return <RefusedRead subject={subject} />;
  const members = people.status === "ok" ? people.data : [];
  const nickname = (grn: string) =>
    members.find((member) => member.userGrn === grn)?.nickname;
  return (
    <PendingInvitations
      org={org}
      invitations={pending.data.invitations.map((invitation) => ({
        id: invitation.id,
        role: invitation.role,
        invitedBy:
          nickname(invitation.createdByGrn) ??
          slugFromGrn(invitation.createdByGrn),
        createdAt: invitation.createdAt,
        expiresAt: invitation.expiresAt,
      }))}
    />
  );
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

  const pendingPart = pending && (
    <PendingPart org={org} pending={pending} people={people} t={t} />
  );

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

  const all: MemberRow[] = people.data.map((person) => {
    const identifier = slugFromGrn(person.userGrn);
    return {
      kind: "person",
      grn: person.userGrn,
      identifier,
      name: person.nickname ?? t("admin.members.noName"),
      href: orgHref(org, `people/${identifier}`),
      status: { tone: "neutral", label: roleLabel(t, person.role) },
      detail: null,
      runsOn: null,
      lastSeen: null,
    };
  });
  const rows = all.filter(
    (row) => choices.inTeam === null || choices.inTeam.has(row.grn),
  );

  return (
    <ListPage title={title} primaryAction={invite}>
      {choices.teamUnread && (
        <RefusedRead subject={t("admin.members.subject.group")}>
          {t("admin.members.groupFilterOff")}
        </RefusedRead>
      )}
      <MemberList
        org={org}
        kind="person"
        rows={rows}
        filters={{
          team: query.team ?? "",
          runs: "",
          teams: choices.teams,
          runsOn: null,
        }}
        teamChoices={choices.teamChoices}
        empty={<EmptyState icon={UserRound} title={t("admin.members.none")} />}
      />
      {pendingPart}
    </ListPage>
  );
}
