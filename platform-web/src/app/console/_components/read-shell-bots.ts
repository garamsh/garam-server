"use server";

import { z } from "zod";

import {
  agentDisplayName,
  directoryAgents,
  lookupAgents,
  lookupChatBots,
  lookupPresence,
  lookupRegisteredBots,
  slugFromGrn,
} from "@/features/orgs";
import type { StatusTone } from "@/components/status-dot";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { agentHealth } from "./agent-status";
import {
  clusterBotState,
  registeredBotState,
  reportedSetups,
} from "./bot-states";

/** A bot as the menu lists it: its name and its state's dot and word. */
export type ShellBot = {
  identifier: string;
  name: string;
  tone: StatusTone;
  state: string;
};

const Org = z.string().min(1);

/**
 * The bots under Bots in the menu, the same ones in the same states as
 * the Bots page lists, failing ones first. Null where the organization's
 * bots were not read; a cluster's or a member's own bots that were not
 * read are left out, and the page says so.
 */
export async function shellBots(org: string): Promise<ShellBot[] | null> {
  const slug = Org.parse(org);
  const [agents, chatBots, registered, presence, locale] = await Promise.all([
    lookupAgents(slug),
    lookupChatBots(slug),
    lookupRegisteredBots(slug),
    lookupPresence(slug),
    readLocale(),
  ]);
  if (agents.status !== "ok") return null;
  const t = translator(locale);
  const reportedSetup = reportedSetups(slug);
  const reported = new Map(agents.data.map((agent) => [agent.grn, agent]));
  const owned = registered.status === "ok" ? registered.data : [];
  const records = directoryAgents({ agents })
    .filter((entry) => !owned.some((bot) => bot.grn === entry.grn))
    .map((entry) => {
      const agent = reported.get(entry.grn);
      const { tone, label } = agentHealth(entry.reported, agent, null, t);
      return {
        identifier: entry.identifier,
        name: agentDisplayName(entry),
        tone,
        state: label,
      };
    });
  const declared = await Promise.all(
    (chatBots.status === "ok" ? chatBots.data : []).map(async (bot) => {
      const { tone, label } = await clusterBotState(
        slug,
        bot,
        t,
        reportedSetup,
      );
      return {
        identifier: slugFromGrn(bot.grn),
        name: bot.name,
        tone,
        state: label,
      };
    }),
  );
  const own = owned
    .filter((bot) => bot.state === "active")
    .map((bot) => {
      const { tone, label } = registeredBotState(bot, presence, t);
      return {
        identifier: slugFromGrn(bot.grn),
        name: bot.name,
        tone,
        state: label,
      };
    });
  const all: ShellBot[] = [...records, ...declared, ...own];
  return [
    ...all.filter((bot) => bot.tone === "danger"),
    ...all.filter((bot) => bot.tone !== "danger"),
  ];
}
