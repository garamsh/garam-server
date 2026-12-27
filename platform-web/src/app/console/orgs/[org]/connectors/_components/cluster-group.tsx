import {
  CONNECTOR,
  getOrg,
  listHostedOperators,
  listInstanceBots,
  listModelRoutes,
  lookupAgents,
  lookupApps,
  lookupInstallations,
  lookupInstanceContact,
  lookupInstanceReport,
  lookupInstances,
  lookupOperators,
  lookupProjects,
  slugFromGrn,
  type App,
} from "@/features/orgs";
import { Banner } from "@garam/design/components/banner";
import { Button } from "@garam/design/ui/button";
import { readLocale } from "@/lib/locale-server";
import { translator, type Translate } from "@/lib/messages";
import { modelPathTrouble } from "@/lib/model-route-state";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { RefusedRead } from "../../../../_components/refused-read";
import {
  SettingsGroup,
  SettingsRow,
} from "../../../../_components/settings/frame";
import {
  CreateInstanceDialog,
  CreateInstanceTrigger,
} from "../services/[app]/_components/create-instance-dialog";
import { InstallDialog } from "../services/_components/install-dialog";
import { ConnectOperatorDialog } from "../clusters/_components/connect-operator-dialog";
import {
  AllowBotsDialog,
  ProgramMenu,
} from "../clusters/_components/program-menu";
import { pairOperators } from "../clusters/_components/operator-pairs";
import {
  PlaceList,
  type AppPlace,
  type Place,
} from "../clusters/_components/place-list";
import { reportsSource } from "../clusters/_components/reports-source";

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
async function appPlaces(
  org: string,
  t: Translate,
  canDisconnect: (installation: string) => boolean,
): Promise<{
  places: AppPlace[];
  refused: boolean;
  unreachable: boolean;
  connector: boolean;
  install: App | undefined;
  registered: number;
  /** Whether the connector program holds bot hosting. */
  connectorHosts: boolean;
}> {
  const [apps, installations, routes] = await Promise.all([
    lookupApps(org),
    lookupInstallations(org),
    listModelRoutes(org),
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
      connectorHosts: false,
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
          const program = app.slug === CONNECTOR;
          // The connector program's report names its version too.
          const [contact, bots] = await Promise.all([
            program
              ? lookupInstanceReport(org, app.slug, identifier)
              : lookupInstanceContact(org, app.slug, identifier),
            listInstanceBots(org, app.slug, identifier),
          ]);
          return {
            kind: "app",
            identifier,
            name: instance.name,
            app: program ? undefined : app.name,
            installation: app.slug,
            // The connector program has no page of its own: a
            // cluster of it is wholly its row here.
            href: program
              ? undefined
              : orgHref(org, `connectors/services/${app.slug}/${identifier}`),
            bots: bots.status === "ok" ? bots.data.length : undefined,
            lastContact:
              contact.status !== "ok"
                ? undefined
                : typeof contact.data === "object" && contact.data !== null
                  ? contact.data.lastContactAt
                  : contact.data,
            version:
              contact.status === "ok" &&
              typeof contact.data === "object" &&
              contact.data !== null
                ? contact.data.connectorVersion
                : undefined,
            modelTrouble:
              routes.status === "ok"
                ? modelPathTrouble(
                    routes.data.filter((r) => r.instanceGrn === instance.grn),
                    t,
                  )
                : undefined,
            canDisconnect: canDisconnect(app.slug),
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
    connectorHosts: hosting.has(CONNECTOR),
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
  // Asked first: a row offers disconnecting only where it is not denied.
  const permissions = await checkPermissions(org, {
    register: { action: "iam:operator.register" },
    readReports: { action: "iam:operator.read" },
    install: { action: "iam:installation.create" },
    createInstance: {
      action: "iam:instance.register",
      resource: { type: "installation", id: CONNECTOR },
    },
    disconnect: {
      action: "iam:instance.delete",
      resource: { type: "installation", id: CONNECTOR },
    },
    host: {
      action: "iam:installation.update",
      resource: { type: "installation", id: CONNECTOR },
    },
    uninstall: {
      action: "iam:installation.delete",
      resource: { type: "installation", id: CONNECTOR },
    },
  });
  const [organization, operators, hosted, apps, agents, projects] =
    await Promise.all([
      getOrg(org),
      lookupOperators(org),
      listHostedOperators(org),
      appPlaces(
        org,
        t,
        // Another connector's instance answers its own page's check.
        (installation) =>
          installation === CONNECTOR &&
          permissions.get("disconnect") !== "denied",
      ),
      lookupAgents(org),
      lookupProjects(org),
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
  const canHost = permissions.get("host") !== "denied";
  // Removing is confirmed with the organization's name, so it is offered
  // only where that was read.
  const canRemove =
    organization.status === "ok" && permissions.get("uninstall") !== "denied";
  // Bots cannot reach garam from a cluster until the program holds bot
  // hosting. Before a first cluster the grant is asked for outright;
  // after one, it was withdrawn and the menu allows it again.
  const blocked = apps.connector && !apps.connectorHosts;
  // The dialog is drawn around the whole group, so that the first
  // registration, which moves its button, leaves the token on screen.
  const registers =
    apps.connector && permissions.get("createInstance") !== "denied";
  const actions = (
    <>
      {blocked && apps.registered === 0 && canHost && (
        <AllowBotsDialog
          org={org}
          installation={CONNECTOR}
          label={t("places.program.allow")}
          trigger={<Button>{t("places.program.allow")}</Button>}
        />
      )}
      {registers && <CreateInstanceTrigger label="places.register" />}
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
    </>
  );
  const connecting = (
    <>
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

  const menu = apps.connector && (canHost || canRemove) && (
    <ProgramMenu
      org={org}
      orgName={organization.status === "ok" ? organization.data.name : ""}
      installation={CONNECTOR}
      canHost={canHost}
      hosting={apps.connectorHosts}
      canRemove={canRemove}
    />
  );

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

  const list = (
    <PlaceList
      org={org}
      botsHref={orgHref(org, "agents")}
      placesHref={placesHref}
      places={places}
      // With no row to say it of, no report is asked for.
      reports={
        permissions.get("readReports") === "denied" ||
        (places.length === 0 && (!complete || none))
          ? null
          : reportsSource(t, org, hosted)
      }
      count={complete ? places.length : undefined}
      // The button keeps the far end and the ⋯ stands before it. With
      // no cluster yet, the box holds the button instead.
      action={
        <div className="flex flex-wrap items-center justify-end gap-2">
          {menu}
          {!none && actions}
          {connecting}
        </div>
      }
      complete={complete}
      none={none}
      notice={
        <>
          {sources.map(({ subject, status }) =>
            status === "unreachable" ? (
              <ApiUnreachable key={subject} subject={subject} />
            ) : status === "forbidden" ? (
              <RefusedRead key={subject} subject={subject} />
            ) : null,
          )}
          {blocked && apps.registered > 0 && (
            <Banner tone="warn" title={t("places.program.blocked")} />
          )}
          {/* Only a whole list says none is registered. */}
          {none && (
            <SettingsGroup>
              <SettingsRow
                title={t("places.none.title")}
                detail={t("places.none.detail")}
                wrap
              >
                <div className="flex flex-wrap gap-2">{actions}</div>
              </SettingsRow>
            </SettingsGroup>
          )}
        </>
      }
    />
  );
  return registers ? (
    <CreateInstanceDialog
      org={org}
      installation={CONNECTOR}
      label="places.register"
      lead="places.lead"
      nameOnly
      openedBy={register === undefined ? undefined : "register"}
    >
      {list}
    </CreateInstanceDialog>
  ) : (
    list
  );
}
