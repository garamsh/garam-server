import type { Metadata } from "next";
import Link from "next/link";

import { DescriptionList } from "@/components/description-list";
import { Time } from "@/components/time";
import {
  CONNECTOR,
  getApp,
  getInstallation,
  getOrg,
  isPerson,
  lookupInstanceContact,
  lookupInstances,
  lookupOrgMembers,
  lookupProjects,
  personNames,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import { orgHref } from "../../../../../_components/navigation";
import { PageHeader } from "../../../../../_components/page-header";
import { RefusedRead } from "../../../../../_components/refused-read";
import { DetailPage } from "../../../../../_components/templates/detail-page";
import {
  YourAccess,
  accessDecisions,
  readAccess,
} from "../../../../../_components/your-access";
import { appDescription } from "../../_components/app-description";
import { INSTANCES_LABEL, VISIBILITY_LABEL } from "../_components/app-labels";
import { BotHostingControl } from "./_components/bot-hosting-control";
import { CreateInstanceDialog } from "./_components/create-instance-dialog";
import { InstanceTable, type InstanceRow } from "./_components/instance-table";
import { UninstallForm } from "./_components/uninstall-form";

/** Head metadata for an installation's route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("apps.page.title") };
}

type Params = {
  params: Promise<{ org: string; app: string }>;
  searchParams: Promise<{ tab?: string }>;
};

/** What the page says where garam did not show the installation. */
function Unavailable({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <>
      <PageHeader title={title} />
      {children}
    </>
  );
}

/**
 * One installed app (ADR-0192): what it is, the scope it was installed
 * over, its instances with when each last made contact, and
 * uninstalling it.
 *
 * An instance's last contact is read once for each, beside the page's
 * own reads; one that could not be read says so rather than "never".
 * The page asks the server once which actions the caller may take on
 * this installation and leaves out only what it is told is denied
 * (ADR-0103); creating an instance is left out as well where the app
 * runs none, or runs one and it exists. An app that asks to host bots
 * shows whether the installation holds that grant, with the owner's
 * control to grant or withdraw it.
 */
export default async function InstallationPage({
  params,
  searchParams,
}: Params) {
  const [{ org, app }, { tab }] = await Promise.all([params, searchParams]);
  const t = translator(await readLocale());
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "register",
      label: t("apps.page.access.register"),
      check: {
        action: "iam:instance.register",
        resource: { type: "installation", id: app },
      },
    },
    {
      key: "uninstall",
      label: t("apps.page.access.uninstall"),
      check: {
        action: "iam:installation.delete",
        resource: { type: "installation", id: app },
      },
    },
    {
      key: "botHosting",
      label: t("apps.page.access.botHosting"),
      check: {
        action: "iam:installation.update",
        resource: { type: "installation", id: app },
      },
    },
  ]);
  const [
    organization,
    installation,
    record,
    instances,
    projects,
    members,
    readings,
  ] = await Promise.all([
    getOrg(org),
    getInstallation(org, app),
    getApp(org, app),
    lookupInstances(org, app),
    lookupProjects(org),
    lookupOrgMembers(org),
    access,
  ]);
  const permissions = accessDecisions(readings);

  if (
    organization.status === "unreachable" ||
    installation.status === "unreachable" ||
    record.status === "unreachable"
  ) {
    return (
      <Unavailable title={t("apps.page.header")}>
        <ApiUnreachable subject={t("apps.page.subject")} />
      </Unavailable>
    );
  }
  if (installation.status === "forbidden" || record.status === "forbidden") {
    return (
      <Unavailable title={t("apps.page.header")}>
        <RefusedRead subject={t("apps.page.subject")} />
      </Unavailable>
    );
  }

  const i = installation.data;
  const a = record.data;
  const allowed = (name: Parameters<typeof permissions.get>[0]) =>
    permissions.get(name) !== "denied";
  const projectNames =
    projects.status === "ok"
      ? new Map(projects.data.map((project) => [project.grn, project.name]))
      : new Map<string, string>();
  const installedBy =
    members.status === "ok" && isPerson(i.createdBy)
      ? personNames(t, members)(i.createdBy)
      : undefined;
  const appsHref = orgHref(org, "connectors/services");

  // An instance bots run on is a bot cluster, listed in that group and
  // nowhere else.
  const cluster = app === CONNECTOR || i.botHosting;
  const instanceList =
    instances.status === "ok" && !cluster ? instances.data : [];
  const contacts = await Promise.all(
    instanceList.map((instance) =>
      lookupInstanceContact(org, app, slugFromGrn(instance.grn)),
    ),
  );
  const rows: InstanceRow[] = instanceList.map((instance, index) => {
    const contact = contacts[index];
    return {
      identifier: slugFromGrn(instance.grn),
      name: instance.name,
      kind: instance.kind,
      lastContact: contact?.status === "ok" ? contact.data : undefined,
    };
  });
  // `none` admits no instance (404) and `one` admits a second never
  // (409), so the control is offered only where it can succeed.
  const canCreate =
    allowed("register") &&
    (a.instances === "many" ||
      (a.instances === "one" &&
        (instances.status !== "ok" || instances.data.length === 0)));

  const overview = (
    <DescriptionList
      items={[
        {
          term: t("apps.page.description"),
          description: appDescription(t, a) || (
            <span className="text-muted-foreground">{t("apps.none")}</span>
          ),
        },
        {
          term: t("apps.page.scope"),
          description:
            i.projects.length === 0 ? (
              t("apps.page.wholeOrg")
            ) : (
              <ul className="flex flex-col gap-0.5">
                {i.projects.map((grn) => (
                  <li key={grn}>{projectNames.get(grn) ?? slugFromGrn(grn)}</li>
                ))}
              </ul>
            ),
        },
        {
          term: t("apps.page.visibility"),
          description: t(VISIBILITY_LABEL[a.visibility]),
        },
        {
          term: t("apps.page.instances"),
          description: t(INSTANCES_LABEL[a.instances]),
        },
        {
          term: t("apps.page.requests"),
          description:
            a.requestedActions.length === 0 ? (
              <span className="text-muted-foreground">{t("apps.none")}</span>
            ) : (
              <ul className="flex flex-col gap-0.5">
                {a.requestedActions.map((action) => (
                  <li key={action} className="font-mono text-xs">
                    {action}
                  </li>
                ))}
              </ul>
            ),
        },
        ...(a.requestsBotHosting || i.botHosting
          ? [
              {
                term: t("apps.page.hosting"),
                description: (
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <span>
                      {i.botHosting
                        ? t("apps.page.granted")
                        : t("apps.page.notGranted")}
                    </span>
                    {allowed("botHosting") &&
                      (i.botHosting || a.requestsBotHosting) && (
                        <BotHostingControl
                          org={org}
                          installation={app}
                          name={a.name}
                          granted={i.botHosting}
                        />
                      )}
                  </div>
                ),
              },
            ]
          : []),
        {
          term: t("apps.page.installed"),
          description: (
            <span>
              <Time value={i.createdAt} />
              {installedBy && (
                <span className="text-muted-foreground">
                  {t("apps.page.by", { name: installedBy })}
                </span>
              )}
            </span>
          ),
        },
      ]}
    />
  );

  const instancesTab =
    instances.status === "ok" ? (
      <div className="flex flex-col gap-4">
        {canCreate && (
          <div className="flex justify-end">
            <CreateInstanceDialog
              org={org}
              installation={app}
              {...(cluster && {
                label: "places.register",
                lead: "places.lead",
                nameOnly: true,
              })}
            />
          </div>
        )}
        {a.instances === "none" && (
          <p className="text-muted-foreground">{t("apps.page.noInstance")}</p>
        )}
        {cluster ? (
          <p>
            <Link
              href={`${orgHref(org, "connectors")}#bot-clusters`}
              className="underline underline-offset-4"
            >
              {t("apps.page.clusters")}
            </Link>
          </p>
        ) : (
          <InstanceTable
            instancesHref={`${appsHref}/${app}`}
            instances={rows}
          />
        )}
      </div>
    ) : instances.status === "forbidden" ? (
      <RefusedRead subject={t("apps.page.instancesSubject")} />
    ) : (
      <ApiUnreachable subject={t("apps.page.instancesSubject")} />
    );

  return (
    <>
      <DetailPage
        name={a.name}
        idLabel={t("apps.page.id")}
        id={app}
        defaultTab={tab}
        tabs={[
          {
            value: "overview",
            label: t("apps.page.overview"),
            content: overview,
          },
          {
            value: "instances",
            label: t("apps.page.instancesTab"),
            content: instancesTab,
          },
        ]}
        dangerZone={
          allowed("uninstall")
            ? [
                {
                  title: t("apps.page.dangerTitle"),
                  control: (
                    <UninstallForm org={org} installation={app} name={a.name} />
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
