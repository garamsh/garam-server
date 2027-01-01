import Link from "next/link";
import { notFound } from "next/navigation";

import { ControlNotice, NO_FIX } from "@/components/control-notice";
import {
  agentDisplayName,
  getOrg,
  hostedFor,
  listHostedOperators,
  CONNECTOR,
  listModelRoutes,
  lookupAgentEvents,
  lookupAgents,
  lookupChatBots,
  lookupFinishedTasks,
  lookupOperators,
  lookupStatuses,
  type FaceStatus,
  readBotDeclaration,
  readDeclarationOn,
  readBotModelUsage,
  connectorServesHub,
  readBotPlugins,
  readSkills,
  slugFromGrn,
  type BotDeclaration,
  type BotPlugins as BotPluginsData,
  type ModelRoute,
} from "@/features/orgs";
import { MemberMark } from "@/components/member-mark";
import { StatusDot } from "@/components/status-dot";
import { Button } from "@garam/design/ui/button";
import { modelLabel } from "@garam/design/lib/models";
import { CONSOLE_METADATA } from "@/lib/console-metadata";
import { isGrnSegment } from "@/lib/grn";
import { readLocale } from "@/lib/locale-server";
import { checkPermissions } from "@/lib/permission-check";
import { botStatus } from "@/lib/bot-status-words";
import { translator, type Translate } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { BotConnectors } from "../../../../_components/bot-connectors/bot-connectors";
import { readBotConnectors } from "../../../../_components/bot-connectors/read";
import { BotMail } from "../../../../_components/bot-mail/bot-mail";
import { readBotMail } from "../../../../_components/bot-mail/read";
import {
  clusterBotState,
  shownState,
  type ShownState,
  presenceState,
} from "../../../../_components/bot-states";
import { ENGINES } from "../../../../_components/engine-names";
import { chatHref, orgHref } from "../../../../_components/navigation";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { ConsoleBotSkills } from "../../../../_components/skills/bot";
import { Section } from "../../../../_components/section";
import {
  DetailPage,
  type DetailTab,
} from "../../../../_components/templates/detail-page";
import {
  holderOf,
  reportedState,
  type Holder,
} from "../../../../_components/agent-status";
import {
  YourAccess,
  accessDecisions,
  readAccess,
} from "../../../../_components/your-access";
import { workRead } from "../../work/_components/work-rows";
import { ExecutionPanel } from "../_components/execution-panel";
import { usableRoutes } from "../_components/harness-routes";
import { BotEventsCard } from "./_components/bot-events-card";
import { BotLookSetting } from "./_components/bot-look-setting";
import { BotModelUsageCard } from "./_components/bot-model-usage-card";
import { OverviewRow } from "./_components/overview-row";
import { BotMenu } from "./_components/bot-menu";
import { BotPartsMissing } from "./_components/bot-parts-missing";
import { BotPlugins } from "./_components/bot-plugins";
import { BotPorts } from "./_components/bot-ports";
import { BotScreen } from "./_components/bot-screen";
import { BotSettings } from "./_components/bot-settings";
import { BotStatusCard } from "./_components/bot-status-card";
import { BotTools } from "./_components/bot-tools";
import { FinishedTasks } from "./_components/finished-tasks";

/** Head metadata for an agent's route; Next.js reads it by name. */
export const metadata = CONSOLE_METADATA;

/** Why a place stopped a bot's workspace on its own, which a start ends. */
const STOPPED_BY_PLACE = new Set(["EgressLimit", "DiskFull"]);

type Params = {
  params: Promise<{ org: string; agent: string }>;
};

/**
 * One bot: its one state with the two reports folded into it, beside it
 * its details with the generation garam last activated where the read
 * answers one (#1576), and the execution its hosted operator's control service
 * holds (#1170). A bot the organization declared on a cluster (ADR-0303)
 * that no report names is found among the bots it may chat with, and
 * carries none of what only a report says. An identifier neither list
 * names answers 404, and a list that could not be read says so instead.
 * The organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011); inside it, a refused agents list says so. A
 * control service that is missing or unavailable disables only the
 * Execution tab.
 */
export default async function AgentPage({ params }: Params) {
  const { org, agent } = await params;
  // Not an identifier at all, a whole GRN say: no read takes it.
  if (!isGrnSegment(agent)) notFound();
  const locale = await readLocale();
  const t = translator(locale);
  const self = { type: "bot", id: agent } as const;
  // Started before the page's own reads, so it runs beside them.
  const access = readAccess(org, [
    {
      key: "rename",
      label: t("agentPage.accessRename"),
      check: { action: "iam:bot.rename", resource: self },
    },
  ]);
  const agentsRead = lookupAgents(org);
  // Events are of a reported bot's record; asking them of another answers
  // 404, which would take the page down.
  const eventsRead = agentsRead.then((read) =>
    read.status === "ok" &&
    read.data.some((candidate) => slugFromGrn(candidate.grn) === agent)
      ? lookupAgentEvents(org, agent)
      : null,
  );
  // A declared bot's settings are read below, from the cluster it is on.
  const recordSettingsRead = agentsRead.then((read) =>
    read.status === "ok" &&
    read.data.some((candidate) => slugFromGrn(candidate.grn) === agent)
      ? readSettings(org, agent)
      : null,
  );
  const [
    organization,
    agents,
    operators,
    hosted,
    events,
    presence,
    readings,
    plugins,
    modelUsage,
    recordSettings,
    skills,
    may,
    finished,
  ] = await Promise.all([
    getOrg(org),
    agentsRead,
    lookupOperators(org),
    listHostedOperators(org),
    eventsRead,
    lookupStatuses(org),
    access,
    readBotPlugins(org, agent),
    readBotModelUsage(org),
    recordSettingsRead,
    readSkills(org),
    checkPermissions(org, { post: { action: "iam:chat.post" } }),
    lookupFinishedTasks(org, agent),
  ]);

  const fallback = <PageHeader title={t("agentPage.title")} />;
  if (
    organization.status === "unreachable" ||
    agents.status === "unreachable" ||
    operators.status === "unreachable"
  ) {
    return (
      <>
        {fallback}
        <ApiUnreachable subject={t("agentPage.subject")} />
      </>
    );
  }
  if (agents.status === "forbidden") {
    return (
      <>
        {fallback}
        <RefusedRead subject={t("agentPage.subject")} />
      </>
    );
  }

  const reported = agents.data.find(
    (candidate) => slugFromGrn(candidate.grn) === agent,
  );
  let declared;
  if (reported === undefined) {
    const chatBots = await lookupChatBots(org);
    if (chatBots.status !== "ok") {
      return (
        <>
          {fallback}
          {chatBots.status === "unreachable" ? (
            <ApiUnreachable subject={t("agentPage.subject")} />
          ) : (
            <RefusedRead subject={t("agentPage.subject")} />
          )}
        </>
      );
    }
    declared = chatBots.data.find((bot) => slugFromGrn(bot.grn) === agent);
  }
  const bot = reported ?? declared;
  if (bot === undefined) notFound();
  const settings = declared
    ? await readSettings(org, agent, declared.instance)
    : recordSettings;
  const agentGrn = bot.grn;
  const [connectors, mail] = await Promise.all([
    readBotConnectors(org, agent),
    readBotMail(org, agent),
  ]);
  // Whether its cluster says it gives every bot the garam tools.
  const garamTools =
    settings !== null && "declaration" in settings
      ? await connectorServesHub(
          org,
          settings.declaration.installation,
          settings.declaration.instance,
        )
      : false;
  // What the organization calls it, or its identifier where it calls
  // it nothing (ADR-0119).
  const name = agentDisplayName({
    name: bot.name ?? null,
    identifier: agent,
  });
  const decisions = accessDecisions(readings);
  const listed = operators.status === "ok" ? operators.data : [];
  const holder =
    reported &&
    holderOf(
      reported,
      new Map(listed.map((operator) => [operator.grn, operator.name])),
    );
  // Its place has a page only where it is a cluster the caller can list.
  const place = listed.find(
    (operator) => operator.grn === reported?.assignment?.assigneeGrn,
  );
  const usage = plugins.status === "ok" && (
    <BotModelUsageCard
      usage={modelUsage}
      bot={agentGrn}
      t={t}
      locale={locale}
    />
  );
  const declaration =
    settings !== null && "declaration" in settings
      ? settings.declaration
      : null;
  const facts = (declaration ||
    usage ||
    reported?.generation !== undefined) && (
    <div className="divide-y rounded-xl border bg-card px-4.5">
      {declaration?.role && (
        <OverviewRow title={t("orgBots.role")}>{declaration.role}</OverviewRow>
      )}
      {declaration && (
        <OverviewRow title={t("orgBots.model")}>
          {engineWords(declaration, t)}
        </OverviewRow>
      )}
      {usage}
      {reported?.generation !== undefined && (
        <OverviewRow title={t("agentPage.generation")}>
          {reported.generation}
        </OverviewRow>
      )}
    </div>
  );

  const work = finished.status !== "missing" && (
    <FinishedTasks org={org} bot={agent} read={workRead(org, finished)} t={t} />
  );

  const tabs: DetailTab[] = [];
  if (reported) {
    tabs.push(
      {
        value: "overview",
        label: t("agentPage.overview"),
        content: (
          <div className="flex flex-col gap-4">
            <p className="text-muted-foreground">{origin(holder ?? null, t)}</p>
            {facts}
            {work}
            <BotEventsCard
              events={events?.status === "ok" ? events.data : null}
              t={t}
            />
          </div>
        ),
      },
      {
        value: "execution",
        label: t("agentPage.execution"),
        content: (
          <Section
            className="rounded-xl border bg-card p-4"
            title={t("agentPage.execution")}
          >
            {hosted.status === "ok" ? (
              <ExecutionPanel
                org={org}
                agentGrn={agentGrn}
                hosted={hostedFor(
                  hosted.data,
                  "iam:bot.execution-read",
                  reported.assignment?.assigneeGrn,
                )}
              />
            ) : (
              <ControlNotice
                operatorsHref={orgHref(org, "connectors/clusters")}
                reason={hosted.reason}
                fix={NO_FIX}
              />
            )}
          </Section>
        ),
      },
    );
  } else if (facts || work) {
    tabs.push({
      value: "overview",
      label: t("agentPage.overview"),
      content: (
        <div className="flex flex-col gap-4">
          {facts}
          {work}
        </div>
      ),
    });
  }
  if (
    settings !== null ||
    connectors?.status === "ok" ||
    mail?.status === "ok"
  ) {
    tabs.push({
      value: "settings",
      label: t("orgBots.editTitle"),
      content: (
        // The tab already shows the title, so the part is only named by it.
        <section
          aria-label={t("orgBots.editTitle")}
          className="flex flex-col gap-6 rounded-xl border bg-card p-4"
        >
          {settings === null ? null : "declaration" in settings ? (
            <div className="flex flex-col gap-4">
              {declared && (
                <BotLookSetting
                  org={org}
                  bot={agent}
                  grn={declared.grn}
                  look={declared.look}
                />
              )}
              <BotSettings
                org={org}
                bot={agent}
                declaration={settings.declaration}
                routes={settings.routes}
                canManage={settings.canManage}
              />
              <BotTools
                org={org}
                bot={agent}
                declaration={settings.declaration}
              />
            </div>
          ) : settings.unread === "forbidden" ? (
            <RefusedRead subject={t("agentPage.settingsSubject")} />
          ) : (
            <ApiUnreachable subject={t("agentPage.settingsSubject")} />
          )}
          {connectors !== null && (
            <BotConnectors org={org} bot={agent} read={connectors} />
          )}
          {mail !== null && (
            <BotMail
              org={org}
              bot={agent}
              read={mail}
              answererShown={
                connectors?.status === "ok" && connectors.answerer !== null
              }
            />
          )}
        </section>
      ),
    });
  }
  // An organization's bot declared on a cluster carries plugins
  // (garam-bot ADR 0098); a bot with no declaration has no such tab.
  if (plugins.status === "ok") {
    tabs.push({
      value: "plugins",
      label: t("botPlugins.title"),
      content: (
        <Section
          className="rounded-xl border bg-card p-4"
          title={t("botPlugins.title")}
        >
          <BotPlugins
            org={org}
            bot={agent}
            initial={plugins.data}
            catalog={plugins.catalog}
            garamTools={garamTools}
          />
        </Section>
      ),
    });
    // Its workspaces' guest ports and their preview (garam root
    // ADR-0343), in the workspaces its cluster reported a plugin state
    // of; another is typed.
    tabs.push({
      value: "ports",
      label: t("botPorts.title"),
      content: (
        <Section
          className="rounded-xl border bg-card p-4"
          title={t("botPorts.title")}
        >
          <BotPorts
            org={org}
            bot={agent}
            workspaces={workspacesOf(plugins.data)}
          />
        </Section>
      ),
    });
    // Its screen (garam#2995, mvmd ADR 0122): only where the display
    // plugin is on in a workspace and the bot is running.
    const screens = screenWorkspacesOf(plugins.data);
    const running =
      presence.status === "ok" &&
      (presence.data.get(agentGrn) ?? "offline") !== "offline";
    if (screens.length > 0 && running) {
      tabs.push({
        value: "screen",
        label: t("botScreen.title"),
        content: (
          <Section
            className="rounded-xl border bg-card p-4"
            title={t("botScreen.title")}
          >
            <BotScreen org={org} bot={agent} workspaces={screens} />
          </Section>
        ),
      });
    }
  }
  // What the organization gives its bots, on a server that keeps it.
  if (skills.ok) {
    tabs.push({
      value: "skills",
      label: t("skills.title"),
      content: <ConsoleBotSkills org={org} bot={{ id: agentGrn, name }} />,
    });
  }
  const state = declared && (await clusterBotState(org, declared, t));
  const shown = state && shownState(state, presence, agentGrn, t);
  // What its declaration asks for goes ahead of what its place reported,
  // which follows it.
  const reason =
    typeof state?.availability === "object" ? state.availability.reason : "";
  const stopped = declaration
    ? declaration.paused === true
    : reason === "Paused";
  // The settings are read only for one who may place the bot, the right
  // that stops and starts it.
  const run =
    declared || declaration
      ? {
          act:
            stopped || STOPPED_BY_PLACE.has(reason)
              ? ("start" as const)
              : ("stop" as const),
          denied: settings === null ? t("agentPage.run.denied") : null,
        }
      : undefined;
  // A working bot has its account, whatever the routes read now says.
  const noRoute =
    declared &&
    state?.tone !== "ok" &&
    settings !== null &&
    "declaration" in settings
      ? missingRoute(settings.declaration, settings.routes)
      : null;
  // The one state the header says, with where the bot runs.
  const head = reported
    ? presence.status === "ok"
      ? headState(
          botStatus(reportedState(reported), t),
          presence.data.get(agentGrn),
          t,
        )
      : undefined
    : shown;
  const where = declared?.instanceName ?? holder?.name;
  const placeHref =
    place && orgHref(org, `connectors/clusters/${slugFromGrn(place.grn)}`);
  // More than the header says is said only where the bot is not well.
  const reportedUnwell =
    reported && botStatus(reportedState(reported), t).tone !== "ok";
  return (
    <div className="mx-auto flex w-full max-w-220 flex-col gap-6">
      <DetailPage
        mark={
          <MemberMark
            kind="agent"
            grn={agentGrn}
            name={name}
            size={64}
            look={declared?.look}
          />
        }
        name={name}
        statusUnder
        status={
          <div className="flex flex-wrap items-center gap-x-2 text-muted-foreground">
            {head && <StatusDot {...head} />}
            {where &&
              (placeHref ? (
                <Link
                  href={placeHref}
                  className="rounded-sm text-muted-foreground underline-offset-4 outline-none hover:underline focus-visible:ring-3 focus-visible:ring-ring/50"
                >
                  {where}
                </Link>
              ) : (
                <span className="text-muted-foreground">{where}</span>
              ))}
          </div>
        }
        actions={
          <>
            {may.get("post") !== "denied" && (
              <Button asChild variant="outline" className="h-9.5 px-4">
                <Link href={chatHref(org, agentGrn)}>
                  {t("agentPage.message")}
                </Link>
              </Button>
            )}
            {/* Renaming writes the bot's record, which a declared bot
              no report names has none of: its name is its
              declaration's. Only a declared bot is stopped. */}
            {(reported || run) && (
              <BotMenu
                org={org}
                agent={agent}
                botName={name}
                run={run}
                rename={
                  reported && {
                    name: reported.name ?? null,
                    denied:
                      decisions.get("rename") === "denied"
                        ? t("agentPage.renameDenied")
                        : null,
                  }
                }
              />
            )}
          </>
        }
        summary={
          <>
            <BotPartsMissing org={org} bot={agent} />
            {reported
              ? reportedUnwell && (
                  <BotStatusCard
                    presence={presence}
                    agent={reported}
                    holder={holder ?? null}
                    placeHref={placeHref}
                    t={t}
                  />
                )
              : state &&
                (state.tone !== "ok" || noRoute) && (
                  <section
                    aria-label={t("agentPage.status.label")}
                    className="flex flex-col gap-1 rounded-xl border bg-card p-4"
                  >
                    {state.sentence && <p>{state.sentence}</p>}
                    {state.clusterMessage && (
                      <details>
                        <summary className="cursor-pointer rounded-md text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
                          {t("agentPage.clusterMessage")}
                        </summary>
                        <p className="mt-1 wrap-anywhere whitespace-pre-wrap">
                          {state.clusterMessage}
                        </p>
                      </details>
                    )}
                    {noRoute && (
                      <p className="text-muted-foreground">
                        {t("agentPage.noModelRoute", {
                          harness: noRoute,
                          place: declared!.instanceName,
                        })}
                      </p>
                    )}
                  </section>
                )}
          </>
        }
        tabs={tabs}
      />
      {/* Its one action is renaming, which a declared bot has not. */}
      {reported && <YourAccess readings={readings} />}
    </div>
  );
}

/** The model a declared bot runs on, and the engine that runs it. */
function engineWords(declaration: BotDeclaration, t: Translate): string {
  const harness = declaration.harness ?? "claude-code";
  const engine = ENGINES[harness] ?? harness;
  return declaration.model
    ? `${modelLabel(declaration.model).name}, ${engine}`
    : t("shell.mybots.engineOwn", { engine });
}

type Settings =
  | {
      declaration: BotDeclaration;
      routes: ModelRoute[] | null;
      canManage: boolean;
    }
  | { unread: "forbidden" | "unreachable" };

/**
 * What the settings tab edits, or null where there is nothing to offer:
 * the bot is declared nowhere, or placing it on that instance is denied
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
      manage: {
        action: "iam:instance.register",
        resource: { type: "installation", id: CONNECTOR },
      },
    }),
    listModelRoutes(org),
  ]);
  if (permissions.get("edit") === "denied") return null;
  if (!declaration) return { unread: unread! };
  return {
    declaration,
    routes: routes.status === "ok" ? routes.data : null,
    canManage: permissions.get("manage") !== "denied",
  };
}

/**
 * The harness of a bot that signs in with a key its place holds, where
 * that place reported no model route of the harness's provider; null
 * where there is one, or the routes could not be read. A cluster takes an
 * absent `auth` as an API key (garam-bot AUTH-1).
 */
function missingRoute(
  declaration: BotDeclaration,
  routes: ModelRoute[] | null,
): string | null {
  if (routes === null || declaration.auth === "subscription") return null;
  const harness = declaration.harness ?? "claude-code";
  return usableRoutes(routes, declaration.instance, harness).length === 0
    ? harness
    : null;
}

/** The workspaces a bot's cluster reported a plugin state of, by name. */
function workspacesOf(plugins: BotPluginsData): string[] {
  const names = plugins.plugins.flatMap((p) =>
    p.states.map((state) => state.attachment),
  );
  return [...new Set(names)].sort();
}

/** The workspaces where the display plugin is applied, by name. */
function screenWorkspacesOf(plugins: BotPluginsData): string[] {
  const names = plugins.plugins
    .filter((p) => p.name === "display" && p.enabled)
    .flatMap((p) =>
      p.states
        .filter((st) => st.state === "Applied")
        .map((st) => st.attachment),
    );
  return [...new Set(names)].sort();
}

/** Where a bot garam holds a report of came from, said by what holds it. */
function origin(holder: Holder | null, t: Translate): string {
  if (holder === null) return t("agentPage.originNone");
  return t("agentPage.originBy", { name: holder.name });
}

/**
 * A reported bot's presence as its page's header says it. One without an
 * entry is offline, save one that is on, which stays "On".
 */
function headState(
  state: ShownState,
  status: FaceStatus | undefined,
  t: ReturnType<typeof translator>,
): ShownState {
  return status === undefined && state.tone === "ok"
    ? state
    : presenceState(status ?? "offline", t);
}
