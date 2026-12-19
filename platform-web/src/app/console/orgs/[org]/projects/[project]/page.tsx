import type { Metadata } from "next";
import {
  KIND_LABEL,
  getOrg,
  getProject,
  listProjectMembers,
  lookupAgents,
  lookupRegisteredBots,
  lookupOrgMembers,
  memberLabel,
  memberName,
  resolveTeamMembers,
  teamCandidates,
} from "@/features/orgs";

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
import { DeleteProjectDialog } from "./_components/delete-project-dialog";
import { RenameProjectForm } from "./_components/rename-project-form";
import { MemberTable } from "../../../../_components/membership/member-table";

/** Head metadata for a project's route; Next.js reads it by name. */
export const metadata: Metadata = { title: "Project — garam" };

type Params = { params: Promise<{ org: string; project: string }> };

const FALLBACK_TITLE = "Project";
const FALLBACK_DESCRIPTION = "A project of this organization.";

/**
 * One project: who is in it and who can be added, then its settings,
 * with deleting it, once its name is typed, in the danger zone. It is
 * laid out as a team's page is, on the same membership parts.
 *
 * The organization's members and agents are read beside the project so
 * each membership, which is a bare GRN, can be shown by name and type.
 * The organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011). Inside one it can read, a refused project
 * says so, and a refused list of people or agents leaves those members
 * shown by identifier and marked unchecked.
 *
 * The page asks the server once which of its writes the caller may
 * take, and leaves out only those it answers are denied.
 */
export default async function ProjectPage({ params }: Params) {
  const { org, project } = await params;
  const scope = { type: "project", id: project } as const;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "rename",
      label: "Rename it",
      check: { action: "iam:project.update", resource: scope },
    },
    {
      key: "add",
      label: "Add members",
      check: { action: "iam:project.member-add", resource: scope },
    },
    {
      key: "remove",
      label: "Remove members",
      check: { action: "iam:project.member-remove", resource: scope },
    },
    {
      key: "delete",
      label: "Delete it",
      check: { action: "iam:project.delete", resource: scope },
    },
  ]);
  const [organization, read, members, people, agents, registered, readings] =
    await Promise.all([
      getOrg(org),
      getProject(org, project),
      listProjectMembers(org, project),
      lookupOrgMembers(org),
      lookupAgents(org),
      lookupRegisteredBots(org),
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
        <PageHeader title={FALLBACK_TITLE} description={FALLBACK_DESCRIPTION} />
        <ApiUnreachable subject="this project" />
      </div>
    );
  }
  if (read.status === "forbidden" || members.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={FALLBACK_TITLE} description={FALLBACK_DESCRIPTION} />
        <RefusedRead subject="this project" />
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
    resolved.length === 1 ? "1 membership" : `${resolved.length} memberships`;

  const overview = (
    <>
      <section aria-labelledby="members-title" className="flex flex-col gap-3">
        <h2 id="members-title" className="text-base">
          Members
        </h2>
        <MemberTable
          org={org}
          scope={{ kind: "project", id: project, name }}
          removable={may.get("remove") !== "denied"}
          members={resolved.map((member) => ({
            grn: member.grn,
            identifier: member.identifier,
            type: KIND_LABEL[member.kind],
            name: memberName(member),
            named: member.label !== null,
            sentence: memberLabel(member),
            lookup: member.lookup,
            listed: member.kind === "agent" ? "agents" : "members",
            ...(member.owner === null ? {} : { owner: member.owner }),
          }))}
        />
      </section>
      {may.get("add") !== "denied" && (
        <AddMemberForm
          org={org}
          scope={{ kind: "project", id: project, name }}
          candidates={teamCandidates(members.data, people, directory)}
          unlisted={unlisted}
        />
      )}
    </>
  );

  const settings = may.get("rename") !== "denied" && (
    <section
      aria-labelledby="rename-title"
      className="rounded-xl border bg-card"
    >
      <div className="flex flex-col gap-1 border-b px-4 py-3">
        <h2 id="rename-title" className="text-base">
          Name
        </h2>
        <p className="text-muted-foreground">
          The project&apos;s identifier and members stay as they are.
        </p>
      </div>
      <div className="p-4">
        <RenameProjectForm org={org} project={project} name={name} />
      </div>
    </section>
  );
  const deletable = may.get("delete") !== "denied";

  return (
    <>
      <DetailPage
        name={name}
        idLabel="Project identifier"
        id={project}
        tabs={[
          { value: "overview", label: "Overview", content: overview },
          ...(settings || deletable
            ? [{ value: "settings", label: "Settings", content: settings }]
            : []),
        ]}
        dangerZone={
          deletable
            ? [
                {
                  title: "Delete project",
                  control: (
                    <DeleteProjectDialog
                      org={org}
                      project={project}
                      projectName={name}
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
