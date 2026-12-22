import Link from "next/link";

import {
  CONNECTOR,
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
  lookupProjects,
  slugFromGrn,
  type App,
} from "@/features/orgs";
import { Banner } from "@garam/design/components/banner";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { RefusedRead } from "../../../../_components/refused-read";
import { AdvancedSection } from "../../../../_components/templates/advanced-section";
import { Section } from "../../../../_components/section";
import { CreateInstanceDialog } from "../services/[app]/_components/create-instance-dialog";
import { InstallDialog } from "../services/_components/install-dialog";
import { ConnectOperatorDialog } from "../clusters/_components/connect-operator-dialog";
import { ModelRoutes } from "../clusters/_components/model-routes";
import { pairOperators } from "../clusters/_components/operator-pairs";
import {
  PlaceTable,
  type AppPlace,
  type Place,
} from "../clusters/_components/place-table";
import { PluginRegistries } from "../clusters/_components/plugin-registries";
import { reportsSource } from "../clusters/_components/reports-source";
import { TrustedSigners } from "../clusters/_components/trusted-signers";

/**
 * The instances that are places bots run: the connector program's,
 * which are the clusters the organization registered, and those of any
 * other connector granted bot hosting, each with its last contact. An
 * instance that hosts no bot stays on its own connector's page.
 * `refused` and `unreachable` say a read was not answered, so a short
 * list is never taken for a whole one. `connector` is whether the
 * organization installed the connector program, `install` what
 * installing it takes where it has not, and `registered` how many
 * clusters it registered.
 */
async function appPlaces(org: string): Promise<{
  places: AppPlace[];
  refused: boolean;
  unreachable: boolean;
  connector: boolean;
  install: App | undefined;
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
      install: undefined,
      registered: 0,
    };
  }
  const installed = new Set(
    installations.data.map((i) => slugFromGrn(i.appGrn)),
  );
  const hosting = new Set(
    installations.data
      .filter((i) => i.botHosting)
      .map((i) => slugFromGrn(i.appGrn)),
  );
  const running = apps.data.filter(
    (app) =>
      installed.has(app.slug) &&
      app.instances !== "none" &&
      (app.slug === CONNECTOR || hosting.has(app.slug)),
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
            app: app.slug === CONNECTOR ? undefined : app.name,
            href: orgHref(org, `connectors/services/${app.slug}/${identifier}`),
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
    install: installed.has(CONNECTOR)
      ? undefined
      : apps.data.find((app) => app.slug === CONNECTOR),
    registered: listed
      .filter((l) => l.slug === CONNECTOR)
      .reduce((n, l) => n + l.places.length, 0),
  };
}

/**
 * The bot clusters group (ADR-0204): the organization's clusters, each
 * a manager and the control service whose record names it (ADR-0124),
 * and the connector program's instances (ADR-0192), each on one row and
 * nowhere else on the screen. A list garam refused or did not answer is
 * said, never shown as empty.
 *
 * An organization's bots run on a cluster it registered (garam
 * ADR-0325): **Register a bot cluster** creates the connector program's
 * new instance, installing the program first where it is not and coming
 * back with `?register`, which opens the registration, and where
 * none is registered the group says the bots have nowhere to run.
 *
 * Connecting a cluster starts by registering, which is
 * `iam:operator.register`; the group leaves the control out only where
 * the server answers that denial. `?connect` opens its dialog, which is
 * where a cluster's own setup sends a person to connect its second
 * identity, and `?connect=<id>` chooses that manager. When each cluster
 * last made contact is its hosted control service's to answer (#1047),
 * read in the browser under `iam:operator.read`.
 */
export async function ClusterGroup({
  org,
  connect,
  register,
}: {
  org: string;
  connect: string | undefined;
  register?: string;
}) {
  const t = translator(await readLocale());
  const [
    operators,
    hosted,
    apps,
    agents,
    modelRoutes,
    registries,
    trustPolicy,
    projects,
    permissions,
  ] = await Promise.all([
    lookupOperators(org),
    listHostedOperators(org),
    appPlaces(org),
    lookupAgents(org),
    listModelRoutes(org),
    listPluginRegistryCredentials(org),
    readTrustPolicy(org),
    lookupProjects(org),
    checkPermissions(org, {
      rename: { action: "iam:org.update" },
      register: { action: "iam:operator.register" },
      readReports: { action: "iam:operator.read" },
      install: { action: "iam:installation.create" },
      createInstance: {
        action: "iam:instance.register",
        resource: { type: "installation", id: CONNECTOR },
      },
    }),
  ]);

  const placesHref = orgHref(org, "connectors/clusters");
  const clusters =
    operators.status === "ok" ? pairOperators(operators.data) : [];
  const openManagers = clusters.flatMap((row) =>
    row.manager && !row.controlService ? [row.manager] : [],
  );

  // One way to add a cluster (ADR-0354): a name, and the connector
  // program's new instance shows the token its chart installs with.
  // Where the program is not installed yet, the same button installs it
  // first. The older Operator registration opens only from the link a
  // cluster's own setup sends a person to.
  const actions = (
    <>
      {apps.connector && permissions.get("createInstance") !== "denied" && (
        <CreateInstanceDialog
          org={org}
          installation={CONNECTOR}
          label="places.register"
          lead="places.lead"
          nameOnly
          openedBy={register === undefined ? undefined : "register"}
        />
      )}
      {apps.install && permissions.get("install") !== "denied" && (
        <InstallDialog
          org={org}
          app={apps.install}
          projects={
            projects.status === "ok"
              ? projects.data.map(({ grn, name }) => ({ grn, name }))
              : []
          }
          label="places.register"
          next="register"
        />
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
    // The connector program itself: its grant of bot hosting and its
    // removal.
    ...(apps.connector
      ? [
          {
            id: "connector-program",
            title: t("places.program.title"),
            content: (
              <Link
                href={orgHref(org, `connectors/services/${CONNECTOR}`)}
                className="underline underline-offset-4"
              >
                {t("places.program.open")}
              </Link>
            ),
          },
        ]
      : []),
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
    <Section
      region
      title={t("nav.places")}
      description={t("places.lead")}
      count={complete ? places.length : undefined}
      action={<div className="flex flex-wrap gap-2">{actions}</div>}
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
    </Section>
  );
}
