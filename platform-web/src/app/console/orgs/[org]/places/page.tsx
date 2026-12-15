import type { Metadata } from "next";

import { Button } from "@garam/design/ui/button";
import {
  getOrg,
  listHostedOperators,
  listInstanceBots,
  lookupAgentEnrollments,
  lookupAgentSupervisors,
  lookupAgents,
  lookupApps,
  lookupInstallations,
  lookupInstanceContact,
  lookupInstances,
  lookupOperators,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { ApproveHostDialog } from "../../../_components/approve-host-dialog";
import { InactiveButton } from "../../../_components/inactive-button";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { ConnectOperatorDialog } from "./_components/connect-operator-dialog";
import { pairOperators } from "./_components/operator-pairs";
import {
  PlaceTable,
  type AppPlace,
  type Place,
  type PlaceAgent,
} from "./_components/place-table";
import { reportsSource } from "./_components/reports-source";

/** Head metadata for the places route; Next.js reads it by name. */
export const metadata: Metadata = { title: "Places — garam" };

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ connect?: string }>;
};

const TITLE = "Places";
const DESCRIPTION = "Where bots run: your clusters, PCs and apps.";

const DENIED = "No policy lets you manage PCs.";

/**
 * The instances of every installed app that runs any, each with its
 * last contact. `refused` and `unreachable` say a read was not
 * answered, so a short list is never taken for a whole one.
 */
async function appPlaces(org: string): Promise<{
  places: AppPlace[];
  refused: boolean;
  unreachable: boolean;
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
        return { status: instances.status, places: [] };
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
      return { status: instances.status, places };
    }),
  );
  return {
    places: listed.flatMap((l) => l.places),
    refused: listed.some((l) => l.status === "forbidden"),
    unreachable: listed.some((l) => l.status === "unreachable"),
  };
}

/**
 * Where the organization's bots run, one list (ADR-0204): its clusters,
 * each a manager and the control service whose record names it
 * (ADR-0124), its PCs and the PCs waiting to join (ADR-0082,
 * ADR-0111), and its app instances (ADR-0192). A PC says how it
 * isolates its bot and, where a member hosts the bot by accepting the
 * organization's request, whose it is (ADR-0315); stopping it is on its
 * bot's page. A list garam refused or
 * did not answer is said, never shown as empty.
 *
 * Connecting a cluster starts by registering, which is
 * `iam:operator.register`; the page leaves the control out only where
 * the server answers that denial. `?connect` opens its dialog, which is
 * where a cluster's own setup sends a person to connect its second
 * identity, and `?connect=<id>` chooses that manager. Where the server
 * denies `iam:bot.enroll`, adding a PC and cancelling its join request
 * stay on the page, inactive, with the reason (ADR-0113). When each cluster
 * last made contact is its hosted control service's to answer (#1047),
 * read in the browser under `iam:operator.read`.
 */
export default async function PlacesPage({ params, searchParams }: Params) {
  const [{ org }, { connect }] = await Promise.all([params, searchParams]);
  const t = translator(await readLocale());
  const [
    organization,
    operators,
    hosted,
    enrollments,
    supervisors,
    apps,
    agents,
    permissions,
  ] = await Promise.all([
    getOrg(org),
    lookupOperators(org),
    listHostedOperators(org),
    lookupAgentEnrollments(org),
    lookupAgentSupervisors(org),
    appPlaces(org),
    lookupAgents(org),
    checkPermissions(org, {
      register: { action: "iam:operator.register" },
      readReports: { action: "iam:operator.read" },
      enroll: { action: "iam:bot.enroll" },
    }),
  ]);

  const placesHref = orgHref(org, "places");
  const clusters =
    operators.status === "ok" ? pairOperators(operators.data) : [];
  const openManagers = clusters.flatMap((row) =>
    row.manager && !row.controlService ? [row.manager] : [],
  );
  const denied = permissions.get("enroll") === "denied" ? DENIED : null;

  const actions = (
    <>
      {denied !== null ? (
        <InactiveButton variant="outline" reason={denied}>
          Add a PC
        </InactiveButton>
      ) : (
        <ApproveHostDialog
          org={org}
          trigger={
            <Button type="button" variant="outline">
              Add a PC
            </Button>
          }
        />
      )}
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
  // The host listing carries no agent record, so the bot's name comes
  // from the organization's list, or its identifier (ADR-0119).
  const nameOf = new Map(bots?.map((bot) => [bot.grn, bot.name]));
  const agentOf = (grn: string): PlaceAgent => ({
    name: nameOf.get(grn) ?? slugFromGrn(grn),
    href: orgHref(org, `agents/${slugFromGrn(grn)}`),
  });
  const pcs = supervisors.status === "ok" ? supervisors.data : [];
  const places: Place[] = [
    ...clusters.map((operator): Place => ({
      kind: "cluster",
      operator,
      bots: bots?.filter(
        (bot) => bot.assignment?.assigneeGrn === operator.manager?.grn,
      ).length,
    })),
    ...pcs.map((supervisor): Place => ({
      kind: "pc",
      identifier: slugFromGrn(supervisor.grn),
      hostName: supervisor.hostName,
      active: supervisor.state === "active",
      agent: agentOf(supervisor.agentGrn),
      lastActivatedAt: supervisor.lastActivatedAt ?? null,
      hostedBy: supervisor.hostedBy
        ? t("botRequests.hostedBy", { name: supervisor.hostedBy.name })
        : null,
      isolation: t(`botRequests.hostIsolation.${supervisor.isolation}`),
    })),
    ...(enrollments.status === "ok" ? enrollments.data : [])
      .filter((listing) => listing.state === "pending")
      .map((listing): Place => ({
        kind: "join",
        id: listing.id,
        hostName: listing.hostName,
        agent: agentOf(listing.agentGrn),
        expiresAt: listing.expiresAt,
      })),
    ...apps.places,
  ];

  const sources = [
    { subject: "this organization's clusters", status: operators.status },
    { subject: "this organization's PCs", status: supervisors.status },
    {
      subject: "this organization's join requests",
      status: enrollments.status,
    },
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
      {/* An empty table beside an unread list would claim there is none. */}
      {(places.length > 0 || complete) && (
        <PlaceTable
          org={org}
          placesHref={placesHref}
          places={places}
          reports={
            permissions.get("readReports") === "denied"
              ? null
              : reportsSource(org, hosted)
          }
          denied={denied}
        />
      )}
    </ListPage>
  );
}
