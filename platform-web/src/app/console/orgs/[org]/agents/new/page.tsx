import { Laptop } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import {
  NO_FIX,
  controlReach,
  type ControlReach,
} from "@/components/control-notice";
import {
  CONNECTOR,
  getOrg,
  hostedFor,
  listHostedOperators,
  listModelRoutes,
  lookupBotPlaces,
  lookupPlaceReport,
  type HostedOperator,
} from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { siteUrl } from "@/lib/site-url";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { EmptyState } from "../../../../_components/empty-state";
import { orgHref } from "../../../../_components/navigation";
import { PageHeader } from "../../../../_components/page-header";
import { Section } from "../../../../_components/section";
import { OperatorTemplates } from "../_components/operator-templates";
import { DeclareBotForm } from "./_components/declare-bot-form";
import { NewAgentWizard } from "./_components/new-agent-wizard";

/** Head metadata for the create-agent route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("agentPage.new.pageTitle") };
}

type Params = { params: Promise<{ org: string }> };

/**
 * The one place a bot is made (ADR-0354), which asks only what the
 * organization's own setup leaves open:
 *
 * - where a cluster of it hosts bots, the bot is declared there
 *   (garam-bot ADR 0097 decision 4), on the model routes that cluster
 *   reported (garam ADR-0341), with a workspace of a WorkspaceClass
 *   that cluster reported;
 * - else, where it registered an operator, a control service creates
 *   it from a published template (#1170), and the wizard says why one
 *   cannot where none can;
 * - else it has no cluster at all, and the page recommends making the
 *   bot on the person's own computer with the app, with registering a
 *   cluster beside it.
 *
 * garam accepts no definition of its own (ADR-0090). Creating is asked
 * of the server as well, and refused here only where it says no.
 */
export default async function NewAgentPage({ params }: Params) {
  const { org } = await params;
  const t = translator(await readLocale());
  const [organization, places, hosted, permissions] = await Promise.all([
    getOrg(org),
    lookupBotPlaces(org),
    listHostedOperators(org),
    checkPermissions(org, {
      create: { action: "iam:bot.create" },
      publish: { action: "iam:bot-template.publish" },
      manage: {
        action: "iam:instance.register",
        resource: { type: "installation", id: CONNECTOR },
      },
    }),
  ]);
  const header = <PageHeader title={t("agentPage.new.title")} />;

  if (organization.status !== "ok") {
    return (
      <>
        {header}
        <ApiUnreachable subject={t("agentPage.new.subject")} />
      </>
    );
  }

  // A refused create falls through to the wizard, which says so.
  if (
    places.status === "ok" &&
    places.data.length > 0 &&
    permissions.get("create") !== "denied"
  ) {
    const [routes, reports] = await Promise.all([
      listModelRoutes(org),
      Promise.all(
        places.data.map(async (place) => ({
          key: `${place.installation}/${place.instance}`,
          read: await lookupPlaceReport(
            org,
            place.installation,
            place.instance,
          ),
        })),
      ),
    ]);
    const answered = reports.flatMap(({ key, read }) =>
      read.status === "ok" ? [{ key, ...read.data }] : [],
    );
    return (
      <div className="flex flex-col gap-6">
        {header}
        <DeclareBotForm
          org={org}
          places={places.data}
          canManage={permissions.get("manage") !== "denied"}
          routes={routes.status === "ok" ? routes.data : null}
          defaultEngine={routes.defaultEngine}
          classes={Object.fromEntries(answered.map((r) => [r.key, r.classes]))}
          namespaces={Object.fromEntries(
            answered.map((r) => [r.key, r.namespaces]),
          )}
          // A report that was not read says nothing of a connection.
          unconnected={answered
            .filter((r) => r.lastContactAt === null)
            .map((r) => r.key)}
        />
      </div>
    );
  }

  if (hosted.status === "ok" && hosted.operators.length === 0) {
    return (
      <div className="flex flex-col gap-6">
        {header}
        <EmptyState
          icon={Laptop}
          title={t("agentPage.new.onPc")}
          action={
            <div className="flex flex-wrap justify-center gap-2">
              <Button asChild>
                <a href={siteUrl("/download")}>{t("agentPage.new.download")}</a>
              </Button>
              <Button asChild variant="ghost">
                <Link href={`${orgHref(org, "connectors")}#bot-clusters`}>
                  {t("places.register")}
                </Link>
              </Button>
            </div>
          }
        />
      </div>
    );
  }

  const start: ControlReach<HostedOperator> =
    permissions.get("create") === "denied"
      ? {
          status: "blocked",
          block: { reason: t("console.refusal.permissionDenied"), fix: NO_FIX },
        }
      : hosted.status !== "ok"
        ? { status: "blocked", block: { reason: hosted.reason, fix: NO_FIX } }
        : controlReach(
            t,
            hostedFor(hosted.data, "iam:bot.create"),
            "iam:bot.create",
            "iam:bot-template.read",
          );

  // The wizard already says why no control service is reachable, so
  // the templates show only where one can be read.
  const templates =
    hosted.status === "ok"
      ? hostedFor(hosted.data, "iam:bot-template.read")
      : null;

  return (
    <div className="flex flex-col gap-10">
      <NewAgentWizard
        org={org}
        orgGrn={organization.data.grn}
        start={start}
        controllers={
          hosted.status === "ok"
            ? Object.fromEntries(hosted.operators.map((o) => [o.grn, o.name]))
            : {}
        }
      />
      {templates !== null && (
        <Section region title={t("agentPage.new.templates")}>
          <OperatorTemplates
            org={org}
            orgGrn={organization.data.grn}
            hosted={templates}
            publishDenied={permissions.get("publish") === "denied"}
          />
        </Section>
      )}
    </div>
  );
}
