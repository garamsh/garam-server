import type { Metadata } from "next";
import { notFound } from "next/navigation";
import Link from "next/link";

import {
  agentDisplayName,
  listModelRoutes,
  lookupAgents,
  lookupChatBots,
  readBotDeclaration,
  readBotPlugins,
  readDeclarationOn,
  slugFromGrn,
  type BotDeclaration,
  type ModelRoute,
} from "@/features/orgs";
import { isGrnSegment } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { checkPermissions } from "@/lib/permission-check";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";

import { ApiUnreachable } from "../../../../../_components/api-unreachable";
import { orgHref } from "../../../../../_components/navigation";
import { PageHeader } from "../../../../../_components/page-header";
import { RefusedRead } from "../../../../../_components/refused-read";
import { Section } from "../../../../../_components/section";
import { BotPlugins } from "../_components/bot-plugins";
import { BotSettings } from "../_components/bot-settings";

/** Head metadata for the settings route; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("agentPage.pageTitle") };
}

type Params = { params: Promise<{ org: string; agent: string }> };

/**
 * What a bot's profile leads to for changes it cannot make itself
 * (ADR-0390): the engine and model it is declared with, and its plugins,
 * installed and versioned. A bot declared nowhere, or one that neither
 * read offers, answers 404.
 */
export default async function BotSettingsPage({ params }: Params) {
  const { org, agent } = await params;
  // Not an identifier at all, a whole GRN say: no read takes it.
  if (!isGrnSegment(agent)) notFound();
  const t = translator(await readLocale());
  const [agents, chatBots, plugins] = await Promise.all([
    lookupAgents(org),
    lookupChatBots(org),
    readBotPlugins(org, agent),
  ]);
  const reported =
    agents.status === "ok"
      ? agents.data.find((bot) => slugFromGrn(bot.grn) === agent)
      : undefined;
  const declared =
    chatBots.status === "ok"
      ? chatBots.data.find((bot) => slugFromGrn(bot.grn) === agent)
      : undefined;
  const header = (name: string) => (
    <PageHeader title={t("orgBots.editTitle")} description={name}>
      <Button asChild variant="outline">
        <Link href={orgHref(org, `agents?bot=${agent}`)}>
          {t("botProfile.title")}
        </Link>
      </Button>
    </PageHeader>
  );
  if (agents.status === "unreachable" || chatBots.status === "unreachable") {
    return (
      <>
        {header(agent)}
        <ApiUnreachable subject={t("agentPage.subject")} />
      </>
    );
  }
  const bot = reported ?? declared;
  if (!bot) notFound();
  const settings = await readSettings(org, agent, declared?.instance);
  if (settings === null && plugins.status !== "ok") notFound();
  const name = agentDisplayName({ name: bot.name ?? null, identifier: agent });
  return (
    <>
      {header(name)}
      {settings !== null && (
        <section
          aria-label={t("orgBots.editTitle")}
          className="rounded-xl border bg-card p-4"
        >
          {"declaration" in settings ? (
            <BotSettings
              org={org}
              bot={agent}
              declaration={settings.declaration}
              routes={settings.routes}
            />
          ) : settings.unread === "forbidden" ? (
            <RefusedRead subject={t("agentPage.settingsSubject")} />
          ) : (
            <ApiUnreachable subject={t("agentPage.settingsSubject")} />
          )}
        </section>
      )}
      {plugins.status === "ok" && (
        <div id="plugins" className="scroll-mt-16">
          <Section
            region
            className="rounded-xl border bg-card p-4"
            title={t("botPlugins.title")}
          >
            <BotPlugins
              org={org}
              bot={agent}
              initial={plugins.data}
              catalog={plugins.catalog}
            />
          </Section>
        </div>
      )}
    </>
  );
}

type Settings =
  | { declaration: BotDeclaration; routes: ModelRoute[] | null }
  | { unread: "forbidden" | "unreachable" };

/**
 * What the form edits, or null where there is nothing to offer: the bot
 * is declared nowhere, or placing it on that instance is denied
 * (iam:bot.place), which is what writing its declaration takes. With
 * `instanceGrn`, the instance the bot is known to be declared on, a
 * declaration that could not be read is answered as `unread`.
 */
async function readSettings(
  org: string,
  agent: string,
  instanceGrn?: string,
): Promise<Settings | null> {
  let declaration;
  let unread;
  if (instanceGrn === undefined) {
    declaration = await readBotDeclaration(org, agent);
  } else {
    const read = await readDeclarationOn(org, instanceGrn, agent);
    if (read.status === "ok") declaration = read.data;
    else unread = read.status;
  }
  const instance = instanceGrn
    ? slugFromGrn(instanceGrn)
    : declaration?.instance;
  if (instance === undefined || (!declaration && !unread)) return null;
  const [permissions, routes] = await Promise.all([
    checkPermissions(org, {
      edit: {
        action: "iam:bot.place",
        resource: { type: "instance", id: instance },
      },
    }),
    listModelRoutes(org),
  ]);
  if (permissions.get("edit") === "denied") return null;
  if (!declaration) return { unread: unread! };
  return {
    declaration,
    routes: routes.status === "ok" ? routes.data : null,
  };
}
