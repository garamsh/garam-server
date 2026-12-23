import type { Metadata } from "next";

import {
  getGroup,
  getOrg,
  lookupOrgMembers,
  lookupProjects,
  slugFromGrn,
} from "@/features/orgs";
import { parseGrn } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import { PageHeader } from "../../../../../_components/page-header";
import { RefusedRead } from "../../../../../_components/refused-read";
import { DetailPage } from "../../../../../_components/templates/detail-page";
import {
  YourAccess,
  accessDecisions,
  readAccess,
} from "../../../../../_components/your-access";
import {
  TeamAccess,
  type GrantRow,
  type GrantTarget,
} from "./_components/team-access";

/** Head metadata for a team's permissions, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("teams.w.title") };
}

type Params = { params: Promise<{ org: string; team: string }> };

/**
 * The roles a team gives its members (ADR-0363). It is the console's
 * alone: administering an organization is not on the screen both apps
 * draw (garam ADR-0402), whose team menu opens this page.
 */
export default async function TeamAccessPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org, team } = await params;
  const [organization, read, people, projects, readings] = await Promise.all([
    getOrg(org),
    getGroup(org, team),
    lookupOrgMembers(org),
    lookupProjects(org),
    readAccess(org, [
      {
        key: "give",
        label: t("teams.access.give"),
        check: { action: "iam:policy.attach" },
      },
    ]),
  ]);
  const may = accessDecisions(readings);
  if (
    organization.status === "unreachable" ||
    read.status === "unreachable" ||
    people.status === "unreachable"
  ) {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("teams.w.title")} />
        <ApiUnreachable subject={t("teams.page.subject")} />
      </div>
    );
  }
  if (read.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("teams.w.title")} />
        <RefusedRead subject={t("teams.page.subject")} />
      </div>
    );
  }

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

  return (
    <>
      <DetailPage
        name={read.data.name}
        idLabel={t("teams.page.idLabel")}
        id={team}
        tabs={[
          {
            value: "access",
            label: t("teams.page.access"),
            content: (
              <TeamAccess
                org={org}
                team={team}
                grants={grants}
                targets={targets}
                writable={may.get("give") !== "denied"}
              />
            ),
          },
        ]}
      />
      <YourAccess readings={readings} />
    </>
  );
}
