import { Banner } from "@garam/design/components/banner";
import {
  CONNECTOR,
  listConnectionProviders,
  listConnections,
  lookupApps,
  lookupBots,
  lookupInstallations,
  lookupProjects,
  slugFromGrn,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { RefusedRead } from "../../../../_components/refused-read";
import { Section } from "../../../../_components/section";
import { AppTable } from "../services/_components/app-table";
import { Connections } from "./connections";

// What garam's callback says of a connect it finished (ADR-0342).
const RESULTS = ["connected", "denied", "failed"] as const;
type Result = (typeof RESULTS)[number];

function resultOf(value: string | undefined): Result | undefined {
  return RESULTS.find((result) => result === value);
}

/**
 * The services group: the outside services the organization's bots use.
 * It holds the accounts it connected (ADR-0342), each with whether its
 * grant still renews and which bots may be given its access token, and
 * the connectors it may install (ADR-0192), save the connector program,
 * whose instances are the clusters of the other group. Each of the two
 * is read for itself, so a refused or unanswered one is said and the
 * other is still shown.
 *
 * An administrator connects, reconnects and disconnects here and
 * chooses the bots; the group asks once whether the caller may
 * (`iam:org.update`) and leaves the controls out only on an explicit
 * deny, so the API refuses an unanswered check (ADR-0103). Installing
 * (`iam:installation.create`) is left out the same way.
 *
 * garam's callback sends the browser back with the connection's name
 * and how the connect ended, which the group says above the list.
 */
export async function ServiceGroup({
  org,
  connection,
  result,
}: {
  org: string;
  connection: string | undefined;
  result: string | undefined;
}) {
  const [
    connections,
    providers,
    bots,
    apps,
    installations,
    projects,
    permissions,
    locale,
  ] = await Promise.all([
    listConnections(org),
    listConnectionProviders(org),
    lookupBots(org),
    lookupApps(org),
    lookupInstallations(org),
    lookupProjects(org),
    checkPermissions(org, {
      write: { action: "iam:org.update" },
      install: { action: "iam:installation.create" },
    }),
    readLocale(),
  ]);
  const t = translator(locale);
  const ended = resultOf(result);

  const installed = new Set(
    installations.status === "ok"
      ? installations.data.map((installation) =>
          slugFromGrn(installation.appGrn),
        )
      : [],
  );
  const services =
    apps.status === "ok"
      ? apps.data.filter((app) => app.slug !== CONNECTOR)
      : [];

  return (
    <Section region title={t("connections.group")}>
      {connections.status === "unreachable" ? (
        <ApiUnreachable subject={t("connections.subject")} />
      ) : connections.status === "forbidden" ? (
        <RefusedRead subject={t("connections.subject")} />
      ) : (
        <>
          {ended && connection && (
            <Banner
              tone={
                ended === "connected"
                  ? "ok"
                  : ended === "denied"
                    ? "info"
                    : "warn"
              }
              title={t(`connections.result.${ended}`, { name: connection })}
            >
              {t(`connections.result.${ended}Hint`)}
            </Banner>
          )}
          <Connections
            org={org}
            locale={locale}
            connections={connections.data}
            providers={providers.status === "ok" ? providers.data : []}
            bots={bots.status === "ok" ? bots.data : undefined}
            canWrite={permissions.get("write") !== "denied"}
          />
        </>
      )}
      {apps.status === "unreachable" ||
      installations.status === "unreachable" ? (
        <ApiUnreachable subject={t("apps.subject")} />
      ) : apps.status === "forbidden" ? (
        <RefusedRead subject={t("apps.subject")} />
      ) : (
        services.length > 0 && (
          <AppTable
            org={org}
            appsHref={orgHref(org, "connectors/services")}
            canInstall={permissions.get("install") !== "denied"}
            projects={
              projects.status === "ok"
                ? projects.data.map(({ grn, name }) => ({ grn, name }))
                : []
            }
            apps={services.map((app) => ({
              ...app,
              installed: installed.has(app.slug),
            }))}
          />
        )
      )}
    </Section>
  );
}
