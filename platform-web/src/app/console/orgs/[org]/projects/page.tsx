import type { Metadata } from "next";

import { getOrg, lookupProjects, slugFromGrn } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { CreateProjectDialog } from "./_components/create-project-dialog";
import { ProjectTable } from "./_components/project-table";

/** Head metadata for the projects route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("projects.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The organization's projects as a list, and the dialog that creates
 * one more. The page asks the server once whether the caller may
 * create, and leaves the control out only on an explicit deny; an
 * unanswered check renders it and the API refuses (ADR-0103).
 *
 * The organization is read beside the list so that a refused list is
 * a state of its own: a caller who is not a member is still answered
 * not-found by that read (ADR-0011).
 */
export default async function ProjectsPage({ params }: Params) {
  const t = translator(await readLocale());
  const { org } = await params;
  const [organization, projects, permissions] = await Promise.all([
    getOrg(org),
    lookupProjects(org),
    checkPermissions(org, { create: { action: "iam:project.create" } }),
  ]);

  const create =
    permissions.get("create") === "denied" ? undefined : (
      <CreateProjectDialog org={org} />
    );

  if (
    organization.status === "unreachable" ||
    projects.status === "unreachable"
  ) {
    return (
      <ListPage title={t("projects.title")}>
        <ApiUnreachable subject={t("projects.subject")} />
      </ListPage>
    );
  }

  return (
    <ListPage
      title={t("projects.title")}
      count={projects.status === "ok" ? projects.data.length : undefined}
      // An empty list holds the action itself, so it is not offered
      // twice.
      primaryAction={
        (projects.status !== "ok" || projects.data.length > 0) && create
      }
    >
      {projects.status === "forbidden" ? (
        <RefusedRead subject={t("projects.subject")} />
      ) : (
        <ProjectTable
          org={org}
          emptyAction={create}
          rows={projects.data.map((project) => ({
            name: project.name,
            identifier: slugFromGrn(project.grn),
            roles: project.roles,
          }))}
        />
      )}
    </ListPage>
  );
}
