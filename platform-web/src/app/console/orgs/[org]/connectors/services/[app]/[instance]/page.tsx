import type { Metadata } from "next";

import { DescriptionList } from "@/components/description-list";
import { Time } from "@/components/time";
import {
  CONNECTOR,
  getInstallation,
  getInstance,
  getOrg,
  isPerson,
  listInstanceBots,
  listInstanceKeys,
  lookupBotAvailability,
  lookupInstanceReport,
  lookupOrgMembers,
  personNames,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../../../_components/api-unreachable";
import { PageHeader } from "../../../../../../_components/page-header";
import { RefusedRead } from "../../../../../../_components/refused-read";
import { DetailPage } from "../../../../../../_components/templates/detail-page";
import {
  YourAccess,
  accessDecisions,
  readAccess,
} from "../../../../../../_components/your-access";
import { LastContactCell } from "../_components/instance-table";
import { declaredBotState } from "./_components/declared-bot-state";
import { DeclaredBots } from "./_components/declared-bots";
import { DeleteInstanceForm } from "./_components/delete-instance-form";
import { KeysPanel } from "./_components/keys-panel";
import { ReissueTokenForm } from "./_components/reissue-token-form";

/** Head metadata for an instance's route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("apps.instance.title") };
}

type Params = {
  params: Promise<{ org: string; app: string; instance: string }>;
  searchParams: Promise<{ tab?: string }>;
};

/** What the page says where garam did not show the instance. */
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
 * One instance of an installed app (ADR-0192): what it says it is, when
 * it last made contact, the bots declared on it and whether each can
 * take a message (ADR-0197), its keys and where each stands, a new
 * registration token for it, and deleting it. Its kind is shown as the
 * text it was stored as.
 *
 * Every action here is decided on the installation (`iam:instance.*`),
 * so the page asks the server once about it and leaves out only what it
 * is told is denied (ADR-0103).
 */
export default async function InstancePage({ params, searchParams }: Params) {
  const [{ org, app, instance }, { tab }] = await Promise.all([
    params,
    searchParams,
  ]);
  const t = translator(await readLocale());
  const installationResource = { type: "installation", id: app } as const;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "read",
      label: t("apps.instance.access.read"),
      check: { action: "iam:instance.read", resource: installationResource },
    },
    {
      key: "reissue",
      label: t("apps.instance.access.reissue"),
      check: { action: "iam:instance.reissue", resource: installationResource },
    },
    {
      key: "delete",
      label: t("apps.instance.access.delete"),
      check: { action: "iam:instance.delete", resource: installationResource },
    },
  ]);
  const [
    organization,
    installation,
    record,
    keys,
    report,
    bots,
    members,
    readings,
  ] = await Promise.all([
    getOrg(org),
    getInstallation(org, app),
    getInstance(org, app, instance),
    listInstanceKeys(org, app, instance),
    lookupInstanceReport(org, app, instance),
    listInstanceBots(org, app, instance),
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
      <Unavailable title={t("apps.instance.header")}>
        <ApiUnreachable subject={t("apps.instance.subject")} />
      </Unavailable>
    );
  }
  if (installation.status === "forbidden" || record.status === "forbidden") {
    return (
      <Unavailable title={t("apps.instance.header")}>
        <RefusedRead subject={t("apps.instance.subject")} />
      </Unavailable>
    );
  }

  const r = record.data;
  const allowed = (name: Parameters<typeof permissions.get>[0]) =>
    permissions.get(name) !== "denied";
  const createdBy =
    members.status === "ok" && isPerson(r.createdBy)
      ? personNames(t, members)(r.createdBy)
      : undefined;

  const overview = (
    <DescriptionList
      items={[
        {
          term: t("apps.instance.description"),
          description: r.description || (
            <span className="text-muted-foreground">{t("apps.none")}</span>
          ),
        },
        {
          term: t("apps.instance.kind"),
          description: r.kind || (
            <span className="text-muted-foreground">{t("apps.notSaid")}</span>
          ),
        },
        ...(app === CONNECTOR
          ? [
              {
                term: t("apps.instance.version"),
                description: (report.status === "ok" &&
                  report.data.connectorVersion) || (
                  <span className="text-muted-foreground">
                    {t("apps.notSaid")}
                  </span>
                ),
              },
            ]
          : []),
        {
          term: t("apps.instance.lastContact"),
          description: (
            <LastContactCell
              value={
                report.status === "ok" ? report.data.lastContactAt : undefined
              }
            />
          ),
        },
        {
          term: t("apps.instance.created"),
          description: (
            <span>
              <Time value={r.createdAt} />
              {createdBy && (
                <span className="text-muted-foreground">
                  {t("apps.page.by", { name: createdBy })}
                </span>
              )}
            </span>
          ),
        },
      ]}
    />
  );

  const keysTab =
    keys.status === "ok" ? (
      <div className="flex flex-col gap-4">
        {allowed("reissue") && (
          <div className="flex justify-end">
            <ReissueTokenForm
              org={org}
              installation={app}
              instance={instance}
              name={r.name}
            />
          </div>
        )}
        <KeysPanel
          org={org}
          installation={app}
          instance={instance}
          keys={keys.data}
          canRevoke={allowed("reissue")}
        />
      </div>
    ) : keys.status === "forbidden" ? (
      <RefusedRead subject={t("apps.instance.keysSubject")} />
    ) : (
      <ApiUnreachable subject={t("apps.instance.keysSubject")} />
    );

  // An app that hosts no bots has none to show; one whose hosting was
  // withdrawn keeps what was declared (docs/architecture/bots.md).
  const showsBots =
    installation.data.botHosting ||
    (bots.status === "ok" && bots.data.length > 0);
  const outcomes = report.status === "ok" ? report.data.outcomes : [];
  const running = report.status === "ok" ? report.data.running : [];
  const botsTab = !showsBots ? null : bots.status === "ok" ? (
    <DeclaredBots
      bots={await Promise.all(
        bots.data.map(async (bot) => ({
          id: bot.id,
          name: bot.name,
          state: declaredBotState(
            bot,
            outcomes,
            await lookupBotAvailability(org, bot.id),
            r.name,
            t,
            running,
          ),
        })),
      )}
    />
  ) : bots.status === "forbidden" ? (
    <RefusedRead subject={t("apps.instance.botsSubject")} />
  ) : (
    <ApiUnreachable subject={t("apps.instance.botsSubject")} />
  );

  return (
    <>
      <DetailPage
        name={r.name}
        idLabel={t("apps.page.id")}
        id={instance}
        defaultTab={tab}
        tabs={[
          {
            value: "overview",
            label: t("apps.instance.overview"),
            content: overview,
          },
          ...(botsTab
            ? [
                {
                  value: "bots",
                  label: t("apps.instance.bots"),
                  content: botsTab,
                },
              ]
            : []),
          { value: "keys", label: t("apps.instance.keys"), content: keysTab },
        ]}
        dangerZone={
          allowed("delete")
            ? [
                {
                  title: t("apps.instance.dangerTitle"),
                  control: (
                    <DeleteInstanceForm
                      org={org}
                      installation={app}
                      instance={instance}
                      name={r.name}
                    />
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
