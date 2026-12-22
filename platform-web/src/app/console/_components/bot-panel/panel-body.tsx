"use client";

import { Pencil } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { ControlNotice, NO_FIX } from "@/components/control-notice";
import { StatusDot } from "@/components/status-dot";
import { Time } from "@/components/time";
import type { BotPanel } from "@/features/orgs/actions";
import { slugFromGrn } from "@/lib/grn";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { ExecutionPanel } from "../../orgs/[org]/agents/_components/execution-panel";
import { usableRoutes } from "../../orgs/[org]/agents/_components/harness-routes";
import { holderOf } from "../agent-status";
import type { BotProfile } from "../bot-profile";
import { orgHref } from "../navigation";
import { BotEventsCard } from "./bot-events-card";
import { BotModelUsageCard } from "./bot-model-usage-card";
import { BotPorts } from "./bot-ports";
import { BotScreen } from "./bot-screen";
import { BotStatusCard } from "./bot-status-card";
import { PanelPlugins } from "./panel-plugins";
import { PanelFold, PanelSection } from "./panel-section";

/** How many pages of a memory show before the rest are asked for. */
const MEMORY_SHOWN = 3;

function Memory({ titles }: { titles: string[] }) {
  const t = useTranslator();
  const [all, setAll] = useState(false);
  const rest = titles.length - MEMORY_SHOWN;
  return (
    <PanelSection title={t("botProfile.memory")}>
      <ul className="flex flex-col gap-1.5">
        {titles.slice(0, all ? undefined : MEMORY_SHOWN).map((title, i) => (
          <li
            key={i}
            className="relative pl-3 wrap-anywhere before:absolute before:top-2 before:left-0 before:size-1 before:rounded-full before:bg-muted-foreground"
          >
            {title}
          </li>
        ))}
      </ul>
      {rest > 0 && (
        <Button
          type="button"
          variant="link"
          size="sm"
          className="mt-1.5 h-auto p-0 text-xs text-brand max-sm:h-11"
          aria-expanded={all}
          onClick={() => setAll(!all)}
        >
          {all
            ? t("botProfile.memoryLess")
            : t("botProfile.memoryMore", { count: String(rest) })}
        </Button>
      )}
    </PanelSection>
  );
}

/** A two-column list of what is known, term by term. */
function Facts({ children }: { children: React.ReactNode }) {
  return (
    <dl className="grid grid-cols-[6rem_1fr] gap-x-3 gap-y-1.5">{children}</dl>
  );
}

function Fact({ term, children }: { term: string; children: React.ReactNode }) {
  return (
    <>
      <dt className="text-muted-foreground">{term}</dt>
      <dd className="min-w-0 wrap-anywhere">{children}</dd>
    </>
  );
}

/**
 * What the profile holds below the bot's name: its role, memory,
 * plugins, workspace and state open, and the longer parts folded under
 * them. A part garam refused or has nothing for is left out, never
 * shown empty (ADR-0390).
 */
export function PanelBody({
  profile,
  panel,
  runsOn,
}: {
  profile: BotProfile;
  panel: BotPanel | null;
  runsOn: string;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const org = profile.org;
  const slug = slugFromGrn(profile.grn);
  const settingsHref = orgHref(org, `agents/${slug}/settings`);
  const access = panel?.modelAccess;
  // A working bot has its account, whatever the routes read now says.
  const noRoute =
    access &&
    profile.state.tone !== "ok" &&
    usableRoutes(access.routes, access.instance, access.harness).length === 0
      ? access.harness
      : null;
  const record = panel?.record;
  const holder =
    record &&
    holderOf(
      record.agent,
      new Map(record.holder ? [[record.holder.grn, record.holder.name]] : []),
    );
  return (
    <div className="text-sm">
      {panel?.role && (
        <PanelSection title={t("botProfile.role")}>
          <p className="leading-normal wrap-anywhere">{panel.role}</p>
        </PanelSection>
      )}
      {panel?.memory && panel.memory.titles.length > 0 && (
        <Memory titles={panel.memory.titles} />
      )}
      {panel?.plugins && (
        <PanelPlugins
          org={org}
          bot={slug}
          initial={panel.plugins.data}
          catalog={panel.plugins.catalog}
          addHref={`${settingsHref}#plugins`}
        />
      )}
      {panel?.workspace && (
        <PanelSection
          title={t("botProfile.workspace")}
          action={
            panel.settings ? (
              <Button
                asChild
                variant="ghost"
                size="icon-xs"
                className="max-sm:size-11"
              >
                <Link
                  href={settingsHref}
                  aria-label={t("botProfile.editWorkspace")}
                >
                  <Pencil aria-hidden />
                </Link>
              </Button>
            ) : undefined
          }
        >
          <Facts>
            <Fact term={t("botProfile.space")}>{panel.workspace.space}</Fact>
            {panel.workspace.folders.length > 0 && (
              <Fact term={t("botProfile.folder")}>
                <code className="font-mono text-xs">
                  {panel.workspace.folders.join(", ")}
                </code>
              </Fact>
            )}
            {panel.workspace.engine && (
              <Fact term={t("botProfile.engine")}>
                {panel.workspace.engine}
              </Fact>
            )}
          </Facts>
        </PanelSection>
      )}
      <PanelSection title={t("botProfile.status")}>
        <Facts>
          <Fact term={t("botProfile.state")}>
            <StatusDot {...profile.state} />
            {profile.detail && (
              <p className="text-muted-foreground">{profile.detail}</p>
            )}
            {noRoute && (
              <p className="text-muted-foreground">
                {t("agentPage.noModelRoute", {
                  harness: noRoute,
                  place: profile.placeName ?? "",
                })}
              </p>
            )}
          </Fact>
          <Fact term={t("botProfile.runsOn")}>{runsOn}</Fact>
          <Fact term={t("botProfile.organization")}>
            {t("botProfile.registered")}
          </Fact>
          {panel?.since && (
            <Fact term={t("botProfile.since")}>
              <Time value={panel.since} />
            </Fact>
          )}
          {profile.owner && (
            <Fact term={t("botProfile.owner")}>{profile.owner}</Fact>
          )}
        </Facts>
        {profile.clusterMessage && (
          <details className="mt-2">
            <summary className="cursor-pointer rounded-md text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50">
              {t("agentPage.clusterMessage")}
            </summary>
            <p className="mt-1 wrap-anywhere whitespace-pre-wrap">
              {profile.clusterMessage}
            </p>
          </details>
        )}
      </PanelSection>
      {panel?.ports && (
        <PanelFold title={t("botPorts.title")}>
          <BotPorts org={org} bot={slug} workspaces={panel.ports} />
        </PanelFold>
      )}
      {panel && panel.screens.length > 0 && (
        <PanelFold title={t("botScreen.title")}>
          <BotScreen org={org} bot={slug} workspaces={panel.screens} />
        </PanelFold>
      )}
      {panel?.usage && (
        <PanelFold title={t("botModelUsage.title")}>
          <BotModelUsageCard
            usage={panel.usage}
            bot={profile.grn}
            t={t}
            locale={locale}
          />
        </PanelFold>
      )}
      {record && (
        <>
          <PanelFold title={t("agentPage.events.title")}>
            <BotEventsCard events={record.events} t={t} />
          </PanelFold>
          <PanelFold title={t("agentPage.execution")}>
            {"hosted" in record.execution ? (
              <ExecutionPanel
                org={org}
                agentGrn={profile.grn}
                hosted={record.execution.hosted}
              />
            ) : (
              <ControlNotice
                operatorsHref={orgHref(org, "clusters")}
                reason={record.execution.reason}
                fix={NO_FIX}
              />
            )}
          </PanelFold>
          <PanelFold title={t("botProfile.reports")}>
            <BotStatusCard
              agent={record.agent}
              holder={holder ?? null}
              placeHref={
                record.holder
                  ? orgHref(org, `clusters/${slugFromGrn(record.holder.grn)}`)
                  : undefined
              }
              t={t}
            />
            {record.agent.generation !== undefined && (
              <p className="mt-3 text-muted-foreground">
                {t("agentPage.generation")}: {record.agent.generation}
              </p>
            )}
          </PanelFold>
        </>
      )}
    </div>
  );
}
