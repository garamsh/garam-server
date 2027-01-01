import { Banner } from "@garam/design/components/banner";
import {
  CONNECTOR,
  listConnectionProviders,
  listConnections,
  lookupApps,
  lookupBots,
  lookupInstallations,
  lookupOrgMembers,
  lookupProjects,
  personNames,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { RefusedRead } from "../../../../_components/refused-read";
import {
  SettingsEmpty,
  SettingsSection,
} from "../../../../_components/settings/frame";
import { SayConnectEnd } from "./say-connect-end";
import { ServiceList } from "./service-list";

// What garam's callback says of a connect it finished (ADR-0342).
const RESULTS = ["connected", "denied", "failed"] as const;
type Result = (typeof RESULTS)[number];

function resultOf(value: string | undefined): Result | undefined {
  return RESULTS.find((result) => result === value);
}

// Why garam did not take what Slack installed (ADR-0478 decision 1).
const REASONS = [
  "slack_workspace_taken",
  "slack_other_workspace",
  "slack_enterprise",
] as const;

/**
 * The services group: the outside services the organization's bots use.
 * One list holds the accounts it connected (ADR-0342), the services it
 * may connect and the connectors it may install (ADR-0192), save the
 * connector program, whose instances are the clusters of the other
 * group. Accounts and connectors are each read for themselves, so a
 * refused or unanswered read is said and the rest is still shown.
 *
 * An administrator connects, reconnects and disconnects here and
 * chooses the bots; the group asks once whether the caller may
 * (`iam:connection.manage`) and leaves the controls out only on an
 * explicit deny, so the API refuses an unanswered check (ADR-0103).
 * Installing (`iam:installation.create`) is left out the same way.
 *
 * garam's callback sends the browser back with the connection's name
 * and how the connect ended, and for some why, which the group says
 * above the list.
 */
export async function ServiceGroup({
  org,
  connection,
  result,
  reason,
}: {
  org: string;
  connection: string | undefined;
  result: string | undefined;
  /** Why a connect failed, where garam's callback says it. */
  reason?: string;
}) {
  const [
    connections,
    providers,
    bots,
    apps,
    installations,
    projects,
    members,
    permissions,
    locale,
  ] = await Promise.all([
    listConnections(org),
    listConnectionProviders(org),
    lookupBots(org),
    lookupApps(org),
    lookupInstallations(org),
    lookupProjects(org),
    lookupOrgMembers(org),
    checkPermissions(org, {
      write: { action: "iam:connection.manage" },
      install: { action: "iam:installation.create" },
    }),
    readLocale(),
  ]);
  const t = translator(locale);
  const ended = resultOf(result);
  const why = REASONS.find((known) => known === reason);

  // Absent where garam did not answer them.
  const installed =
    installations.status === "ok"
      ? new Set(
          installations.data.map((installation) =>
            slugFromGrn(installation.appGrn),
          ),
        )
      : undefined;
  const services =
    apps.status === "ok" && installations.status !== "unreachable"
      ? apps.data.filter((app) => app.slug !== CONNECTOR)
      : [];
  // The accounts and what offers one are one subject to the reader, said
  // as the accounts' own read answered before what offers one.
  const accounts =
    connections.status === "ok" ? providers.status : connections.status;
  const appReads = [apps.status, installations.status];
  const offered = providers.status === "ok" ? providers.data : [];
  const nameOf = personNames(t, members);
  const connected = connections.status === "ok" ? connections.data : undefined;
  const rows =
    services.length +
    (connected?.length ?? 0) +
    (connected ? offered.length : 0);
  // Only a whole read says there is nothing.
  const complete = accounts === "ok" && apps.status === "ok";

  return (
    <SettingsSection id="services" title={t("connections.group")}>
      {accounts === "unreachable" ? (
        <ApiUnreachable subject={t("connections.subject")} />
      ) : accounts === "forbidden" ? (
        <RefusedRead subject={t("connections.subject")} />
      ) : null}
      {appReads.includes("unreachable") ? (
        <ApiUnreachable subject={t("apps.subject")} />
      ) : apps.status === "forbidden" ? (
        <RefusedRead subject={t("apps.subject")} />
      ) : null}
      {ended && connection && (
        <SayConnectEnd org={org} name={connection} result={ended} />
      )}
      {connected && ended && connection && (
        <Banner
          tone={
            ended === "connected" ? "ok" : ended === "denied" ? "info" : "warn"
          }
          title={t(`connections.result.${ended}`, { name: connection })}
        >
          {t(
            ended === "failed" && why
              ? `connections.result.${why}`
              : `connections.result.${ended}Hint`,
          )}
        </Banner>
      )}
      {rows > 0 ? (
        <ServiceList
          org={org}
          locale={locale}
          connections={connected}
          connectedBy={Object.fromEntries(
            (connected ?? []).map((each) => [
              each.name,
              nameOf(each.connectedBy),
            ]),
          )}
          providers={offered}
          bots={bots.status === "ok" ? bots.data : undefined}
          apps={services.map((app) => ({
            ...app,
            installed: installed?.has(app.slug),
          }))}
          appsHref={orgHref(org, "connectors/services")}
          projects={
            projects.status === "ok"
              ? projects.data.map(({ grn, name }) => ({ grn, name }))
              : []
          }
          canWrite={permissions.get("write") !== "denied"}
          canInstall={permissions.get("install") !== "denied"}
          unfolded={ended === "connected" ? connection : undefined}
        />
      ) : (
        complete && <SettingsEmpty>{t("connections.empty")}</SettingsEmpty>
      )}
    </SettingsSection>
  );
}
