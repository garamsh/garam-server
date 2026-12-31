import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { roleLabel } from "../../../../_components/role-label";
import { notFound } from "next/navigation";

import { DescriptionList } from "@/components/description-list";
import { MemberMark } from "@/components/member-mark";
import { Time } from "@/components/time";
import { getSession } from "@/features/auth";
import {
  getOrg,
  lookupMemberAccess,
  lookupOrgMembers,
  lookupPresence,
  lookupWorkItems,
  slugFromGrn,
} from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";

import { AccessSources } from "../../../../_components/access-sources";
import { WorkItems } from "../../../../_components/work-items";
import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { PageHeader } from "../../../../_components/page-header";
import { PresenceDot } from "../../../../_components/presence-dot";
import { RefusedRead } from "../../../../_components/refused-read";
import { DetailPage } from "../../../../_components/templates/detail-page";
import type { DangerAction } from "../../../../_components/templates/danger-zone";
import { YourAccess, readAccess } from "../../../../_components/your-access";
import {
  ChangeRole,
  LeaveOrganization,
  RemoveMember,
  SuspendMember,
  TransferOwnership,
} from "./_components/member-controls";

/** Head metadata for a person's route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

type Params = { params: Promise<{ org: string; person: string }> };

/**
 * One person of the organization, on the member layout an agent's page
 * shares (ADR-0113): their mark, name and identifier, their role and
 * since when, where each of their roles comes from (ADR-0363), and
 * what the caller may do here. A person is read from
 * the organization's members, since garam reads no member alone; one
 * the list does not hold answers 404. The organization is read for
 * itself, so one the caller cannot read answers 404 (ADR-0011).
 */
export default async function PersonPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org, person } = await params;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "members",
      label: t("people.member.accessMembers"),
      check: { action: "iam:org.member-list" },
    },
    {
      key: "invite",
      label: t("people.member.accessInvite"),
      check: { action: "iam:org.invitation-manage" },
    },
  ]);
  const [organization, members, session, may] = await Promise.all([
    getOrg(org),
    lookupOrgMembers(org),
    getSession(),
    checkPermissions(org, {
      role: { action: "iam:org.member-role" },
      suspend: { action: "iam:org.member-suspend" },
      remove: { action: "iam:org.member-remove" },
      owner: { action: "iam:org.delete" },
      give: { action: "iam:work.give" },
      update: { action: "iam:work.update" },
    }),
  ]);

  const fallback = <PageHeader title={t("people.member.title")} />;
  if (
    organization.status === "unreachable" ||
    members.status === "unreachable"
  ) {
    return (
      <>
        {fallback}
        <ApiUnreachable subject={t("people.member.subject")} />
      </>
    );
  }
  if (members.status === "forbidden") {
    return (
      <>
        {fallback}
        <RefusedRead subject={t("people.member.membersSubject")} />
      </>
    );
  }
  const member = members.data.find(
    (candidate) => slugFromGrn(candidate.userGrn) === person,
  );
  if (member === undefined) notFound();

  const [presence, work, sources] = await Promise.all([
    lookupPresence(org),
    lookupWorkItems(org, member.userGrn),
    lookupMemberAccess(org, member.userGrn),
  ]);
  const name = member.nickname ?? t("people.noName");
  const isSelf =
    session.status === "signed-in" && session.user.grn === member.userGrn;
  // What is above a member is a role's to give and touch, never a
  // permit's (ADR-0436), so it is read off the caller's own role.
  const administers =
    session.status === "signed-in" &&
    members.data.some(
      (other) => other.userGrn === session.user.grn && other.role !== "member",
    );
  const mayOwn = administers && may.get("owner") !== "denied";
  // Who may touch an owner, or make one, is an owner's alone
  // (ADR-0241); an admin changes members and admins.
  const mayTouch = (act: "role" | "suspend" | "remove") =>
    member.role === "owner"
      ? mayOwn
      : may.get(act) !== "denied" &&
        (member.role === "member" || administers);
  const roles = (["member", "admin", "owner"] as const).filter(
    (candidate) =>
      candidate !== member.role &&
      (candidate === "owner" ? mayOwn : mayTouch("role")) &&
      (candidate !== "admin" || administers),
  );
  const changeRole = !isSelf && (
    <>
      {roles.map((candidate) => (
        <ChangeRole
          key={candidate}
          org={org}
          member={member.userGrn}
          name={name}
          role={candidate}
          from={member.role}
        />
      ))}
      {mayTouch("suspend") && (
        <SuspendMember
          org={org}
          member={member.userGrn}
          name={name}
          suspended={member.suspendedAt !== undefined}
        />
      )}
    </>
  );
  const danger: DangerAction[] = [];
  if (isSelf) {
    danger.push({
      title: t("people.member.leave"),
      control: (
        <LeaveOrganization
          org={org}
          onlyOwner={
            member.role === "owner" &&
            members.data.filter((other) => other.role === "owner").length === 1
          }
        />
      ),
    });
  } else {
    if (mayOwn && member.role !== "owner") {
      danger.push({
        title: t("people.member.handOver"),
        control: (
          <TransferOwnership org={org} member={member.userGrn} name={name} />
        ),
      });
    }
    if (mayTouch("remove")) {
      danger.push({
        title: t("people.member.remove"),
        control: <RemoveMember org={org} member={member.userGrn} name={name} />,
      });
    }
  }
  const role = { tone: "neutral" as const, label: roleLabel(t, member.role) };
  const me = session.status === "signed-in" ? session.user.grn : null;
  const mayMoveWork = may.get("update") === "allowed";
  const movable =
    work.status === "ok" && mayMoveWork
      ? work.data
          .filter((item) => isSelf || item.givenBy === me)
          .map((item) => item.id)
      : [];
  const presenceStatus =
    presence.status === "ok"
      ? (presence.data.get(member.userGrn) ?? "offline")
      : null;

  return (
    <>
      <DetailPage
        mark={
          <MemberMark
            kind="person"
            grn={member.userGrn}
            name={name}
            size={28}
          />
        }
        name={name}
        idLabel={t("people.member.idLabel")}
        id={person}
        status={
          presenceStatus !== null ? (
            <PresenceDot
              status={presenceStatus}
              label={t(`people.presence.${presenceStatus}`)}
            />
          ) : (
            <span className="text-muted-foreground text-xs">
              {presence.status === "forbidden"
                ? t("people.presenceRefused")
                : t("people.presenceUnreachable")}
            </span>
          )
        }
        actions={changeRole || undefined}
        dangerZone={danger.length > 0 ? danger : undefined}
        facts={[
          { term: t("people.member.role"), description: role.label },
          {
            term: t("people.member.status"),
            description:
              member.suspendedAt !== undefined ? (
                <>
                  {t("console.memberList.suspendedChip")}{" "}
                  <Time value={member.suspendedAt} />
                </>
              ) : (
                t("people.member.activeFact")
              ),
          },
          {
            term: t("people.member.since"),
            description: <Time value={member.since} />,
          },
        ]}
        tabs={[
          {
            value: "overview",
            label: t("people.member.overview"),
            content: (
              <div className="flex flex-col gap-6">
                {work.status === "ok" ? (
                  <WorkItems
                    org={org}
                    assignee={member.userGrn}
                    items={work.data}
                    mayGive={may.get("give") === "allowed"}
                    movable={movable}
                  />
                ) : (
                  <p className="text-muted-foreground">
                    {work.status === "forbidden"
                      ? t("people.work.partRefused")
                      : t("people.work.unreachable")}
                  </p>
                )}
                <DescriptionList
                  items={[
                    {
                      term: t("people.member.roleInOrg"),
                      description: role.label,
                    },
                    {
                      term: t("people.member.since"),
                      description: <Time value={member.since} />,
                    },
                  ]}
                />
              </div>
            ),
          },
          {
            value: "access",
            label: t("people.member.access"),
            content: <AccessSources org={org} read={sources} />,
          },
        ]}
      />
      <YourAccess readings={await access} />
    </>
  );
}
