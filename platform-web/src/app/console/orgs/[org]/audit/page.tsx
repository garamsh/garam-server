import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import {
  getOrg,
  isPerson,
  listAuditRecords,
  listIamPolicies,
  lookupAgents,
  lookupGroups,
  lookupOrgMembers,
  lookupProjects,
  personNames,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { AuditTable, type AuditNames } from "./_components/audit-table";

/** Head metadata for the audit route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("audit.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ page?: string }>;
};

/**
 * The organization's audit records, newest first, a page at a time
 * (ADR-0176). The policy service decides the read on `iam:audit.read`,
 * so a refusal is said and never shown as an empty list. The
 * organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011). The page token of the next page is the
 * `page` search parameter.
 */
export default async function AuditPage({ params, searchParams }: Params) {
  const t = translator(await readLocale());
  const [{ org }, { page }] = await Promise.all([params, searchParams]);
  const [organization, records, members, groups, projects, agents, policies] =
    await Promise.all([
      getOrg(org),
      listAuditRecords(org, page),
      lookupOrgMembers(org),
      lookupGroups(org),
      lookupProjects(org),
      lookupAgents(org),
      listIamPolicies(org),
    ]);
  // What the organization calls the objects a record names. A list garam
  // refused or did not answer names nothing, and its objects are read by
  // their identifiers as before.
  const names: Record<string, string> = {};
  if (organization.status === "ok") {
    names[`org/${org}`] = organization.data.name;
  }
  if (members.status === "ok") {
    // Everybody a record names is a member or was one.
    const nameOf = personNames(t, members);
    const named = [
      ...members.data.map((member) => member.userGrn),
      ...(records.status === "ok"
        ? records.data.records.flatMap((r) => [r.subject, r.resource])
        : []),
    ];
    for (const grn of named.filter(isPerson)) {
      names[`user/${slugFromGrn(grn)}`] = nameOf(grn);
    }
  }
  if (groups.status === "ok") {
    for (const group of groups.data) {
      names[`group/${slugFromGrn(group.grn)}`] = group.name;
    }
  }
  if (projects.status === "ok") {
    for (const project of projects.data) {
      names[`project/${slugFromGrn(project.grn)}`] = project.name;
    }
  }
  if (agents.status === "ok") {
    for (const agent of agents.data) {
      if (agent.name) names[`agent/${slugFromGrn(agent.grn)}`] = agent.name;
    }
  }
  if (policies.status === "ok") {
    for (const policy of policies.data)
      names[`policy/${policy.id}`] = policy.name;
  }

  return (
    <ListPage title={t("nav.audit")}>
      {organization.status === "unreachable" ||
      records.status === "unreachable" ? (
        <ApiUnreachable subject={t("audit.subject")} />
      ) : records.status === "forbidden" ? (
        <RefusedRead subject={t("audit.subject")} />
      ) : (
        <>
          <AuditTable
            records={records.data.records}
            names={names satisfies AuditNames}
          />
          {records.data.nextPageToken && (
            <div>
              <Button asChild variant="outline">
                <Link
                  href={`${orgHref(org, "audit")}?page=${encodeURIComponent(records.data.nextPageToken)}`}
                >
                  {t("audit.older")}
                </Link>
              </Button>
            </div>
          )}
        </>
      )}
    </ListPage>
  );
}
