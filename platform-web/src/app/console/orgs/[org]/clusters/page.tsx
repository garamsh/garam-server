import type { Metadata } from "next";
import { Plus } from "lucide-react";
import Link from "next/link";

import {
  getOrg,
  listHostedOperators,
  listInstanceBots,
  listModelRoutes,
  listPluginRegistryCredentials,
  readTrustPolicy,
  lookupAgents,
  lookupApps,
  lookupInstallations,
  lookupInstanceContact,
  lookupInstances,
  lookupOperators,
  slugFromGrn,
} from "@/features/orgs";
import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { AdvancedSection } from "../../../_components/templates/advanced-section";
import { ListPage } from "../../../_components/templates/list-page";
import { CreateInstanceDialog } from "../apps/[app]/_components/create-instance-dialog";
import { ConnectOperatorDialog } from "./_components/connect-operator-dialog";
import { ModelRoutes } from "./_components/model-routes";
import { pairOperators } from "./_components/operator-pairs";
import {
  PlaceTable,
  type AppPlace,
  type Place,
} from "./_components/place-table";
import { PluginRegistries } from "./_components/plugin-registries";
import { reportsSource } from "./_components/reports-source";
import { TrustedSigners } from "./_components/trusted-signers";

/** Head metadata for the places route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("places.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ connect?: string }>;
};

/**
 * The app a cluster an organization registers is an instance of
 * (ADR-0192 decision 11, garam ADR-0325).
 */
const CONNECTOR = "garam-bot-connector";

/**
 * The instances of every installed app that runs any, each with its
 * last contact. `refused` and `unreachable` say a read was not
 * answered, so a short list is never taken for a whole one.
 * `connector` is whether the organization installed the connector, and
 * `registered` how many clusters it registered as its instances.
 */
async function appPlaces(org: string): Promise<{
  places: AppPlace[];
  refused: boolean;
  unreachable: boolean;
  connector: boolean;
  registered: number;
}> {
  const [apps, installations] = await Promise.all([
    lookupApps(org),
    lookupInstallations(org),
  ]);
  if (apps.status !== "ok" || installations.status !== "ok") {
    const statuses = [apps.status, installations.status];
    return {
      places: [],
      refused: statuses.includes("forbidden"),
      unreachable: statuses.includes("unreachable"),
      connector: false,
      registered: 0,
    };
  }
  const installed = new Set(
    installations.data.map((i) => slugFromGrn(i.appGrn)),
  );
  const running = apps.data.filter(
    (app) => installed.has(app.slug) && app.instances !== "none",
  );
  const listed = await Promise.all(
    running.map(async (app) => {
      const instances = await lookupInstances(org, app.slug);
      if (instances.status !== "ok") {
        return { status: instances.status, slug: app.slug, places: [] };
      }
      const places = await Promise.all(
        instances.data.map(async (instance): Promise<AppPlace> => {
          const identifier = slugFromGrn(instance.grn);
          const [contact, bots] = await Promise.all([
            lookupInstanceContact(org, app.slug, identifier),
            listInstanceBots(org, app.slug, identifier),
          ]);
          return {
            kind: "app",
            identifier,
            name: instance.name,
            app: app.name,
            href: orgHref(org, `apps/${app.slug}/${identifier}`),
            bots: bots.status === "ok" ? bots.data.length : undefined,
            lastContact: contact.status === "ok" ? contact.data : undefined,
          };
        }),
      );
      return { status: instances.status, slug: app.slug, places };
    }),
  );
  return {
    places: listed.flatMap((l) => l.places),
    refused: listed.some((l) => l.status === "forbidden"),
    unreachable: listed.some((l) => l.status === "unreachable"),
    connector: installed.has(CONNECTOR),
    registered: listed
      .filter((l) => l.slug === CONNECTOR)
      .reduce((n, l) => n + l.places.length, 0),
  };
}

/**
 * Where the organization's bots run, one list (ADR-0204): its clusters,
 * each a manager and the control service whose record names it
 * (ADR-0124), and its app instances (ADR-0192). A list garam refused
 * or did not answer is said, never shown as empty.
 *
 * An organization's bots run on a cluster it registered (garam
 * ADR-0325): **Register a cluster** opens the connector's new instance,
 * or leads to the apps to install it first, and
 * where none is registered the page says the bots have nowhere to run.
 *
 * Connecting a cluster starts by registering, which is
 * `iam:operator.register`; the page leaves the control out only where
 * the server answers that denial. `?connect` opens its dialog, which is
 * where a cluster's own setup sends a person to connect its second
 * identity, and `?connect=<id>` chooses that manager. When each cluster
 * last made contact is its hosted control service's to answer (#1047),
 * read in the browser under `iam:operator.read`.
 */
export default async function PlacesPage({ params, searchParams }: Params) {
  const [{ org }, { connect }] = await Promise.all([params, searchParams]);
  const t = translator(await readLocale());
  const title = t("nav.places");
  const [
    organization,
    operators,
    hosted,
    apps,
    agents,
    modelRoutes,
    registries,
    trustPolicy,
    permissions,
  ] = await Promise.all([
    getOrg(org),
    lookupOperators(org),
    listHostedOperators(org),
    appPlaces(org),
    lookupAgents(org),
    listModelRoutes(org),
    listPluginRegistryCredentials(org),
    readTrustPolicy(org),
    checkPermissions(org, {
      rename: { action: "iam:org.update" },
      register: { action: "iam:operator.register" },
      readReports: { action: "iam:operator.read" },
      createInstance: {
        action: "iam:instance.register",
        resource: { type: "installation", id: CONNECTOR },
      },
    }),
  ]);

  const placesHref = orgHref(org, "clusters");
  const clusters =
    operators.status === "ok" ? pairOperators(operators.data) : [];
  const openManagers = clusters.flatMap((row) =>
    row.manager && !row.controlService ? [row.manager] : [],
  );

  // One way to add a cluster (ADR-0354): a name, and the connector's
  // new instance shows the token its chart installs with. Where the
  // connector is not installed yet, the same button leads to the apps,
  // where it is installed first: its own page answers 404 until it is.
  // The older Operator registration opens only from the link a
  // cluster's own setup sends a person to.
  const actions = (
    <>
      {apps.connector && permissions.get("createInstance") !== "denied" ? (
        <CreateInstanceDialog
          org={org}
          installation={CONNECTOR}
          label="places.register"
          lead="places.lead"
          nameOnly
        />
      ) : (
        <Button asChild>
          <Link
            href={orgHref(org, apps.connector ? `apps/${CONNECTOR}` : "apps")}
          >
            <Plus />
            {t("places.register")}
          </Link>
        </Button>
      )}
      {connect !== undefined && permissions.get("register") !== "denied" && (
        <ConnectOperatorDialog
          org={org}
          managers={openManagers}
          defaultOpen
          trigger={false}
          defaultManager={
            openManagers.find((manager) => manager.identifier === connect)?.grn
          }
        />
      )}
    </>
  );

  if (organization.status === "unreachable") {
    return (
      <ListPage
        title={title}
        description={t("places.lead")}
        primaryAction={actions}
      >
        <ApiUnreachable subject={t("places.subject")} />
      </ListPage>
    );
  }

  // What the clusters report and what their plugins are read with: the
  // organization's model routes, the credentials of its plugin
  // registries (garam-server ADR 0335) and its trusted signers, each
  // left out where garam refuses the read. Writing one is
  // `iam:org.update`.
  const canWrite = permissions.get("rename") !== "denied";
  const advanced = [
    ...(modelRoutes.status === "forbidden"
      ? []
      : [
          {
            id: "model-routes",
            title: t("modelRoutes.title"),
            content:
              modelRoutes.status === "ok" ? (
                <ModelRoutes routes={modelRoutes.data} t={t} />
              ) : (
                <p className="text-muted-foreground">
                  {t("modelRoutes.unread")}
                </p>
              ),
          },
        ]),
    ...(registries.status === "forbidden"
      ? []
      : [
          {
            id: "plugin-registries",
            title: t("pluginRegistries.title"),
            content:
              registries.status === "ok" ? (
                <PluginRegistries
                  org={org}
                  registries={registries.data}
                  canWrite={canWrite}
                />
              ) : (
                <p className="text-muted-foreground">
                  {t("pluginRegistries.unread")}
                </p>
              ),
          },
        ]),
    ...(trustPolicy.status === "forbidden"
      ? []
      : [
          {
            id: "trusted-signers",
            title: t("settings.signers.title"),
            content:
              trustPolicy.status === "ok" ? (
                <TrustedSigners
                  org={org}
                  view={trustPolicy.data}
                  canWrite={canWrite}
                />
              ) : (
                <p className="text-muted-foreground">
                  {t("settings.signers.unread")}
                </p>
              ),
          },
        ]),
  ];

  const bots = agents.status === "ok" ? agents.data : undefined;
  const places: Place[] = [
    ...clusters.map((operator): Place => ({
      kind: "cluster",
      operator,
      bots: bots?.filter(
        (bot) => bot.assignment?.assigneeGrn === operator.manager?.grn,
      ).length,
    })),
    ...apps.places,
  ];

  const sources = [
    { subject: t("places.clustersSubject"), status: operators.status },
    {
      subject: t("places.appsSubject"),
      status: apps.unreachable
        ? "unreachable"
        : apps.refused
          ? "forbidden"
          : "ok",
    },
  ];
  const complete = sources.every((source) => source.status === "ok");
  // The banner says there is none; an empty table under it would say it
  // twice.
  const none = complete && clusters.length === 0 && apps.registered === 0;

  return (
    <ListPage
      title={title}
      description={t("places.lead")}

      count={complete ? places.length : undefined}
      primaryAction={actions}
    >
      {sources.map(({ subject, status }) =>
        status === "unreachable" ? (
          <ApiUnreachable key={subject} subject={subject} />
        ) : status === "forbidden" ? (
          <RefusedRead key={subject} subject={subject} />
        ) : null,
      )}
      {/* Only a whole list says none is registered. */}
      {none && <Banner tone="info" title={t("places.none.title")} />}
      {/* An empty table beside an unread list would claim there is none. */}
      {(places.length > 0 || (complete && !none)) && (
        <PlaceTable
          placesHref={placesHref}
          places={places}
          reports={
            permissions.get("readReports") === "denied"
              ? null
              : reportsSource(t, org, hosted)
          }
        />
      )}
      <AdvancedSection title={t("settings.advanced")} parts={advanced} />
    </ListPage>
  );
}
