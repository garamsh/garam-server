import type { Metadata } from "next";

import {
  KIND_LABEL,
  getGroup,
  getOrg,
  listGroupMembers,
  lookupAgents,
  lookupProjects,
  lookupRegisteredBots,
  lookupOrgMembers,
  memberLabel,
  memberName,
  resolveTeamMembers,
  slugFromGrn,
  teamCandidates,
} from "@/features/orgs";
import { parseGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { DetailPage } from "../../../../_components/templates/detail-page";
import {
  YourAccess,
  accessDecisions,
  readAccess,
} from "../../../../_components/your-access";
import {
  AddMemberForm,
  type UnlistedKind,
} from "../../../../_components/membership/add-member-form";
import { DeleteTeamDialog } from "./_components/delete-team-dialog";
import { RenameTeamForm } from "./_components/rename-team-form";
import {
  TeamAccess,
  type GrantRow,
  type GrantTarget,
} from "./_components/team-access";
import { MemberTable } from "../../../../_components/membership/member-table";

/** Head metadata for a team's route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("teams.page.pageTitle") };
}

type Params = { params: Promise<{ org: string; team: string }> };

/**
 * One team: who is in it and who can be added, the roles it gives them
 * (its Access tab, ADR-0363), then its settings, with deleting it in
 * the danger zone.
 *
 * The organization's members and agents are read beside the team so
 * each membership, which is a bare GRN, can be shown by name and type.
 * The organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011). Inside one it can read, a refused team says
 * so, and a refused list of people or agents leaves those members
 * shown by identifier and marked unchecked (ADR-0072).
 *
 * The page asks the server once which of its writes the caller may
 * take, and leaves out only those it answers are denied.
 */
export default async function TeamPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org, team } = await params;
  const fallbackTitle = t("teams.page.title");
  const fallbackDescription = t("teams.page.description");
  const group = { type: "group", id: team } as const;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "rename",
      label: t("teams.access.rename"),
      check: { action: "iam:group.update", resource: group },
    },
    {
      key: "add",
      label: t("teams.access.add"),
      check: { action: "iam:group.member-add", resource: group },
    },
    {
      key: "remove",
      label: t("teams.access.remove"),
      check: { action: "iam:group.member-remove", resource: group },
    },
    {
      key: "delete",
      label: t("teams.access.delete"),
      check: { action: "iam:group.delete", resource: group },
    },
    {
      key: "give",
      label: t("teams.access.give"),
      check: { action: "iam:policy.attach" },
    },
  ]);
  const [
    organization,
    read,
    members,
    people,
    agents,
    registered,
    projects,
    readings,
  ] = await Promise.all([
    getOrg(org),
    getGroup(org, team),
    listGroupMembers(org, team),
    lookupOrgMembers(org),
    lookupAgents(org),
    lookupRegisteredBots(org),
    lookupProjects(org),
    access,
  ]);
  const may = accessDecisions(readings);

  if (
    organization.status === "unreachable" ||
    read.status === "unreachable" ||
    members.status === "unreachable" ||
    people.status === "unreachable" ||
    agents.status === "unreachable" ||
    registered.status === "unreachable"
  ) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={fallbackTitle} description={fallbackDescription} />
        <ApiUnreachable subject={t("teams.page.subject")} />
      </div>
    );
  }
  if (read.status === "forbidden" || members.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={fallbackTitle} description={fallbackDescription} />
        <RefusedRead subject={t("teams.page.subject")} />
      </div>
    );
  }

  const name = read.data.name;
  const directory = { agents, registered };
  const resolved = resolveTeamMembers(members.data, people, directory);
  const agentsUnlisted = agents.status === "forbidden";
  const unlisted: UnlistedKind[] = [
    ...(people.status === "forbidden" ? (["members"] as const) : []),
    ...(agentsUnlisted ? (["agents"] as const) : []),
    ...(registered.status === "forbidden"
      ? (["registered bots"] as const)
      : []),
  ];
  const memberships =
    resolved.length === 1
      ? t("membership.count.one")
      : t("membership.count.other", { count: resolved.length });

  const overview = (
    <>
      <section aria-labelledby="members-title" className="flex flex-col gap-3">
        <h2 id="members-title" className="text-base">
          {t("teams.page.members")}
        </h2>
        <MemberTable
          org={org}
          scope={{ kind: "team", id: team, name }}
          removable={may.get("remove") !== "denied"}
          members={resolved.map((member) => ({
            grn: member.grn,
            identifier: member.identifier,
            type: KIND_LABEL[member.kind],
            name: memberName(t, member),
            named: member.label !== null,
            sentence: memberLabel(t, member),
            lookup: member.lookup,
            listed: member.kind === "agent" ? "agents" : "members",
            ...(member.owner === null ? {} : { owner: member.owner }),
          }))}
        />
      </section>
      {may.get("add") !== "denied" && (
        <AddMemberForm
          org={org}
          scope={{ kind: "team", id: team, name }}
          candidates={teamCandidates(members.data, people, directory)}
          unlisted={unlisted}
        />
      )}
    </>
  );

  // A giver is named from the organization's people where listed, and
  // by identifier otherwise; a project the caller cannot list is not
  // offered, and the organization always is.
  const names = new Map(
    people.status === "ok"
      ? people.data.map((person) => [person.userGrn, person.nickname])
      : [],
  );
  const grants: GrantRow[] = read.data.grants.map((grant) => ({
    ...grant,
    kind:
      parseGrn(grant.resourceGrn)?.serviceType === "project"
        ? "project"
        : "organization",
    grantedByName: names.get(grant.grantedBy) ?? slugFromGrn(grant.grantedBy),
  }));
  const targets: GrantTarget[] = [
    {
      grn: organization.data.grn,
      name: organization.data.name,
      kind: "organization",
    },
    ...(projects.status === "ok"
      ? projects.data.map((project) => ({
          grn: project.grn,
          name: project.name,
          kind: "project" as const,
        }))
      : []),
  ];
  const accessTab = (
    <TeamAccess
      org={org}
      team={team}
      grants={grants}
      targets={targets}
      writable={may.get("give") !== "denied"}
    />
  );

  const settings = may.get("rename") !== "denied" && (
    <section
      aria-labelledby="rename-title"
      className="rounded-xl border bg-card"
    >
      <div className="flex flex-col gap-1 border-b px-4 py-3">
        <h2 id="rename-title" className="text-base">
          {t("teams.page.nameTitle")}
        </h2>
        <p className="text-muted-foreground">{t("teams.page.nameNote")}</p>
      </div>
      <div className="p-4">
        <RenameTeamForm org={org} team={team} name={name} />
      </div>
    </section>
  );
  const deletable = may.get("delete") !== "denied";

  return (
    <>
      <DetailPage
        name={name}
        idLabel={t("teams.page.idLabel")}
        id={team}
        tabs={[
          {
            value: "overview",
            label: t("teams.page.members"),
            content: overview,
          },
          {
            value: "access",
            label: t("teams.page.access"),
            content: accessTab,
          },
          ...(settings || deletable
            ? [
                {
                  value: "settings",
                  label: t("teams.page.settings"),
                  content: settings,
                },
              ]
            : []),
        ]}
        dangerZone={
          deletable
            ? [
                {
                  title: t("teams.delete"),
                  control: (
                    <DeleteTeamDialog
                      org={org}
                      team={team}
                      teamName={name}
                      memberships={memberships}
                    />
                  ),
                },
              ]
            : undefined
        }
      />
      <YourAccess readings={readings} />
    </>
  );
}
