import type { Metadata } from "next";
import Link from "next/link";

import {
  getOrg,
  listHostedOperators,
  listInstanceBots,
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
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { ConnectOperatorDialog } from "./_components/connect-operator-dialog";
import { pairOperators } from "./_components/operator-pairs";
import {
  PlaceTable,
  type AppPlace,
  type Place,
} from "./_components/place-table";
import { reportsSource } from "./_components/reports-source";

/** Head metadata for the places route; Next.js reads it by name. */
export const metadata: Metadata = { title: "Places — garam" };

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ connect?: string }>;
};

const TITLE = "Places";
const DESCRIPTION = "Where bots run: your clusters and apps.";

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
 * (ADR-0124), and its app instances (ADR-0192). garam keeps no PC's
 * supervisor (garam ADR-0337). A list garam refused or did not answer
 * is said, never shown as empty.
 *
 * An organization's bots run on a cluster it registered (garam
 * ADR-0325): **Register a cluster** leads to the connector's page,
 * where an instance is created, or to the apps to install it first, and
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
  const [organization, operators, hosted, apps, agents, permissions] =
    await Promise.all([
      getOrg(org),
      lookupOperators(org),
      listHostedOperators(org),
      appPlaces(org),
      lookupAgents(org),
      checkPermissions(org, {
        register: { action: "iam:operator.register" },
        readReports: { action: "iam:operator.read" },
      }),
    ]);

  const placesHref = orgHref(org, "places");
  const clusters =
    operators.status === "ok" ? pairOperators(operators.data) : [];
  const openManagers = clusters.flatMap((row) =>
    row.manager && !row.controlService ? [row.manager] : [],
  );

  const registerCluster = (
    <Button asChild>
      <Link href={orgHref(org, apps.connector ? `apps/${CONNECTOR}` : "apps")}>
        Register a cluster
      </Link>
    </Button>
  );
  const actions = (
    <>
      {registerCluster}
      {permissions.get("register") !== "denied" && (
        <ConnectOperatorDialog
          org={org}
          managers={openManagers}
          defaultOpen={connect !== undefined}
          defaultManager={
            openManagers.find((manager) => manager.identifier === connect)?.grn
          }
        />
      )}
    </>
  );

  if (organization.status === "unreachable") {
    return (
      <ListPage title={TITLE} description={DESCRIPTION} primaryAction={actions}>
        <ApiUnreachable subject="this organization's places" />
      </ListPage>
    );
  }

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
    { subject: "this organization's clusters", status: operators.status },
    {
      subject: "this organization's app places",
      status: apps.unreachable
        ? "unreachable"
        : apps.refused
          ? "forbidden"
          : "ok",
    },
  ];
  const complete = sources.every((source) => source.status === "ok");

  return (
    <ListPage
      title={TITLE}
      description={DESCRIPTION}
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
      {complete && clusters.length === 0 && apps.registered === 0 && (
        <Banner tone="info" title="No cluster is registered">
          This organization&apos;s bots have nowhere to run until you register a
          cluster it operates.{" "}
          {apps.connector
            ? "Create an instance of garam-bot connector, then install its chart on the cluster with the token and values garam shows."
            : "Install garam-bot connector from Apps, create an instance of it, then install its chart on the cluster with the token and values garam shows."}
        </Banner>
      )}
      {/* An empty table beside an unread list would claim there is none. */}
      {(places.length > 0 || complete) && (
        <PlaceTable
          placesHref={placesHref}
          places={places}
          reports={
            permissions.get("readReports") === "denied"
              ? null
              : reportsSource(org, hosted)
          }
        />
      )}
    </ListPage>
  );
}
