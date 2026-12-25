import type { Metadata } from "next";
import Link from "next/link";
import { ArrowRight } from "lucide-react";

import { Banner } from "@garam/design/components/banner";
import { DescriptionList } from "@/components/description-list";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import { Button } from "@garam/design/ui/button";
import {
  getOperator,
  getOperatorDelegation,
  getOrg,
  isPerson,
  listHostedOperators,
  listOperatorKeys,
  lookupOperators,
  lookupOrgMembers,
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
import {
  OperatorReportsProvider,
  ProvidedImages,
  ProvidedLastContact,
  ProvidedReportsNotice,
} from "../_components/operator-reports";
import { keyConnection, liveKeys } from "../_components/operator-status";
import { reportsSource } from "../_components/reports-source";
import { ControlEndpointForm } from "./_components/control-endpoint-form";
import { DelegationForm } from "./_components/delegation-form";
import { DeleteOperatorForm } from "./_components/delete-operator-form";
import { KeysPanel } from "./_components/keys-panel";
import { OperatorDetailsForm } from "./_components/operator-details-form";

/** Head metadata for an operator's route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("places.op.title") };
}

type Params = {
  params: Promise<{ org: string; operator: string }>;
  searchParams: Promise<{ tab?: string }>;
};

/** A settings card inside a tab: a title and its form. */
function SettingsCard({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="rounded-xl border bg-card">
      <h2 className="border-b px-4 py-3 text-base">{title}</h2>
      <div className="p-4">{children}</div>
    </section>
  );
}

/** What the page says where garam did not show the operator. */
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
 * One operator (ADR-0074): what it is, its keys (ADR-0102), its control
 * service and delegation, its settings, and deleting it.
 *
 * The organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011). Inside one it can read, a refused operator
 * says so, and a refused list says it was not checked rather than
 * none. garam never dials an operator (ADR-0012), so a key's last
 * sign-in is garam's one sign of it; the images it runs and its last
 * contact are the hosted operator's control service's to report
 * (#1047), read in the browser under `iam:operator.read`.
 *
 * The page asks the server once which of its actions the caller may
 * take, and leaves out only what it is told is denied (ADR-0103).
 */
export default async function OperatorPage({ params, searchParams }: Params) {
  const [{ org, operator }, { tab }] = await Promise.all([
    params,
    searchParams,
  ]);
  const t = translator(await readLocale());
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "readReports",
      label: t("places.op.access.readReports"),
      check: { action: "iam:operator.read" },
    },
    {
      key: "update",
      label: t("places.op.access.update"),
      check: { action: "iam:operator.update" },
    },
    {
      key: "register",
      label: t("places.op.access.register"),
      check: { action: "iam:operator.register" },
    },
    {
      key: "reissue",
      label: t("places.op.access.reissue"),
      check: { action: "iam:operator.reissue" },
    },
    {
      key: "delegate",
      label: t("places.op.access.delegate"),
      check: { action: "iam:operator.delegate" },
    },
    {
      key: "delete",
      label: t("places.op.access.delete"),
      check: { action: "iam:operator.delete" },
    },
  ]);
  const [
    organization,
    record,
    keys,
    delegation,
    operators,
    members,
    hosted,
    readings,
  ] = await Promise.all([
    getOrg(org),
    getOperator(org, operator),
    listOperatorKeys(org, operator),
    getOperatorDelegation(org, operator),
    lookupOperators(org),
    lookupOrgMembers(org),
    listHostedOperators(org),
    access,
  ]);
  const permissions = accessDecisions(readings);

  if (
    organization.status === "unreachable" ||
    record.status === "unreachable"
  ) {
    return (
      <Unavailable title={t("places.op.header")}>
        <ApiUnreachable subject={t("places.op.subject")} />
      </Unavailable>
    );
  }
  if (record.status === "forbidden") {
    return (
      <Unavailable title={t("places.op.header")}>
        <RefusedRead subject={t("places.op.subject")} />
      </Unavailable>
    );
  }

  const o = record.data;
  const allowed = (name: Parameters<typeof permissions.get>[0]) =>
    permissions.get(name) !== "denied";
  // A cluster manager whose control service names it is set up as one
  // Operator (ADR-0124); the setup reads that from its address.
  const control =
    operators.status === "ok"
      ? operators.data.find((other) => other.manager === o.grn)
      : undefined;
  const setupHref = `${orgHref(org, "connectors/clusters")}/${operator}/connect${
    control === undefined ? "" : `?pair=${slugFromGrn(control.grn)}`
  }`;
  const registeredBy =
    members.status === "ok" && isPerson(o.registeredBy)
      ? personNames(t, members)(o.registeredBy)
      : undefined;
  const keyList = keys.status === "ok" ? keys.data : null;
  const connection = keyList ? keyConnection(keyList) : null;
  // garam issues a key to an operator holding no live one under either
  // action, and any other under re-issuing alone
  // (`platform/internal/api/operator_key.go`).
  const canIssue =
    keyList !== null && liveKeys(keyList).length === 0
      ? allowed("register") || allowed("reissue")
      : allowed("reissue");

  const overview = (
    <div className="flex flex-col gap-8">
      <DescriptionList
        items={[
          {
            term: t("places.op.description"),
            description: o.description || (
              <span className="text-muted-foreground">
                {t("places.op.none")}
              </span>
            ),
          },
          {
            term: t("places.op.signsIn"),
            description: connection ? (
              <StatusDot tone={connection.tone} label={t(connection.label)} />
            ) : (
              <span className="text-muted-foreground">
                {t("places.op.notChecked")}
              </span>
            ),
          },
          // Why the list says a cluster is not connected.
          ...(operators.status === "ok" &&
          o.manager === undefined &&
          control === undefined
            ? [
                {
                  term: t("places.op.controlService"),
                  description: (
                    <span className="text-muted-foreground">
                      {t("places.state.noControl")}
                    </span>
                  ),
                },
              ]
            : []),
          ...(allowed("readReports")
            ? [
                {
                  term: t("places.op.images"),
                  description: <ProvidedImages grn={o.grn} />,
                },
                {
                  term: t("places.op.lastContact"),
                  description: <ProvidedLastContact grn={o.grn} />,
                },
              ]
            : []),
          {
            term: t("places.op.registered"),
            description: (
              <span>
                <Time value={o.createdAt} />
                {registeredBy && (
                  <span className="text-muted-foreground">
                    {t("places.op.by", { name: registeredBy })}
                  </span>
                )}
              </span>
            ),
          },
        ]}
      />
    </div>
  );
  const overviewTab = allowed("readReports") ? (
    <OperatorReportsProvider source={reportsSource(t, org, hosted)}>
      <div className="flex flex-col gap-4">
        <ProvidedReportsNotice
          operatorsHref={orgHref(org, "connectors/clusters")}
        />
        {overview}
      </div>
    </OperatorReportsProvider>
  ) : (
    overview
  );

  const keysTab =
    keys.status === "ok" ? (
      <KeysPanel
        org={org}
        operator={operator}
        keys={keys.data}
        setupHref={setupHref}
        canIssue={canIssue}
        canRevoke={allowed("reissue")}
      />
    ) : keys.status === "forbidden" ? (
      <RefusedRead subject={t("places.op.keysSubject")} />
    ) : (
      <ApiUnreachable subject={t("places.op.keysSubject")} />
    );

  const controlTab = (
    <div className="flex flex-col gap-4">
      {control && (
        <DescriptionList
          items={[
            {
              term: t("places.op.controlService"),
              description: (
                <span>
                  <Link
                    href={`${orgHref(org, "connectors/clusters")}/${slugFromGrn(control.grn)}`}
                    className="underline-offset-4 hover:underline"
                  >
                    {control.name}
                  </Link>{" "}
                  <span className="font-mono text-xs text-muted-foreground">
                    {slugFromGrn(control.grn)}
                  </span>
                </span>
              ),
            },
          ]}
        />
      )}
      {allowed("delegate") ? (
        <ControlEndpointForm
          org={org}
          operator={operator}
          endpoint={o.controlEndpoint}
        />
      ) : (
        <DescriptionList
          items={[
            {
              term: t("places.op.endpoint"),
              description: o.controlEndpoint ?? (
                <span className="text-muted-foreground">
                  {t("places.op.none")}
                </span>
              ),
            },
          ]}
        />
      )}
    </div>
  );

  const delegationTab =
    delegation.status === "unreachable" ? (
      <Banner tone="warn" title={t("places.op.delegationNotRead")} />
    ) : delegation.status === "forbidden" ? (
      <RefusedRead subject={t("places.op.delegationSubject")} />
    ) : (
      <DelegationForm
        org={org}
        operator={operator}
        canChange={allowed("delegate")}
        delegation={delegation.status === "ok" ? delegation.data : null}
        controllers={
          operators.status === "ok"
            ? operators.data
                .filter((c) => c.grn !== o.grn)
                .map((c) => ({
                  grn: c.grn,
                  name: c.name,
                  identifier: slugFromGrn(c.grn),
                }))
            : []
        }
      />
    );

  const settingsTab = (
    <div className="flex flex-col gap-6">
      {allowed("update") && (
        <SettingsCard title={t("places.op.settingsName")}>
          <OperatorDetailsForm
            org={org}
            operator={operator}
            name={o.name}
            description={o.description}
          />
        </SettingsCard>
      )}
    </div>
  );

  return (
    <>
      <DetailPage
        name={o.name}
        idLabel={t("places.op.id")}
        id={operator}
        status={
          connection ? (
            <StatusDot tone={connection.tone} label={t(connection.label)} />
          ) : undefined
        }
        actions={
          keyList !== null && liveKeys(keyList).length === 0 && canIssue ? (
            <Button asChild>
              <Link href={setupHref}>
                {t("places.op.finishSetup")}
                <ArrowRight />
              </Link>
            </Button>
          ) : undefined
        }
        defaultTab={tab}
        tabs={[
          {
            value: "overview",
            label: t("places.op.overview"),
            content: overviewTab,
          },
          { value: "keys", label: t("places.op.keys"), content: keysTab },
          {
            value: "control",
            label: t("places.op.controlService"),
            content: controlTab,
          },
          {
            value: "delegation",
            label: t("places.op.delegation"),
            content: delegationTab,
          },
          {
            value: "settings",
            label: t("places.op.settings"),
            content: settingsTab,
          },
        ]}
        dangerZone={
          allowed("delete")
            ? [
                {
                  title: t("places.op.dangerTitle"),
                  control: (
                    <DeleteOperatorForm
                      org={org}
                      operator={operator}
                      name={o.name}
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
