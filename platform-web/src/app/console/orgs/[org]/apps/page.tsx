import type { Metadata } from "next";

import {
  lookupApps,
  lookupInstallations,
  lookupProjects,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { AppTable } from "./_components/app-table";

/** Head metadata for the apps route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("apps.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The apps the organization may install and which of them it has
 * (ADR-0192): its own and every public one, each installed once. An
 * installed app opens the page of its installation; an app not yet
 * installed opens a dialog saying what installing writes, which only
 * an owner may do (`iam:installation.create`). The page leaves the
 * install out only where the server answers that denial, so a check
 * that could not be asked still offers it and the API refuses.
 */
export default async function AppsPage({ params }: Params) {
  const { org } = await params;
  const t = translator(await readLocale());
  const [apps, installations, projects, permissions] = await Promise.all([
    lookupApps(org),
    lookupInstallations(org),
    lookupProjects(org),
    checkPermissions(org, { install: { action: "iam:installation.create" } }),
  ]);

  const installed = new Set(
    installations.status === "ok"
      ? installations.data.map((installation) =>
          slugFromGrn(installation.appGrn),
        )
      : [],
  );

  return (
    <ListPage
      title={t("nav.apps")}
      description={t("apps.description")}
      count={apps.status === "ok" ? apps.data.length : undefined}
    >
      {apps.status === "unreachable" ||
      installations.status === "unreachable" ? (
        <ApiUnreachable subject={t("apps.subject")} />
      ) : apps.status === "forbidden" ? (
        <RefusedRead subject={t("apps.subject")} />
      ) : (
        <AppTable
          org={org}
          appsHref={orgHref(org, "apps")}
          canInstall={permissions.get("install") !== "denied"}
          projects={
            projects.status === "ok"
              ? projects.data.map(({ grn, name }) => ({ grn, name }))
              : []
          }
          apps={apps.data.map((app) => ({
            ...app,
            installed: installed.has(app.slug),
          }))}
        />
      )}
    </ListPage>
  );
}
