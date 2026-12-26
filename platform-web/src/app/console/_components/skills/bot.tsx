"use client";

import { useMemo } from "react";

import {
  type BotSkillsPort,
  BotSkillsTab,
} from "@garam/design/skills/bot-skills.tsx";
import { SkillsProvider } from "@garam/design/skills/env.tsx";

import { readBotSkills, readSkillText } from "@/features/orgs/actions";

import { taken, useSkillsEnv } from "./skills-port";

/**
 * What an organization gives one of its bots. A bot in the
 * organization's seat is given that alone, and nothing is added or
 * turned off here.
 */
export function ConsoleBotSkills({
  org,
  bot,
}: {
  org: string;
  bot: { id: string; name: string };
}) {
  const env = useSkillsEnv();
  const port = useMemo<BotSkillsPort>(
    () => ({
      skills: () => taken(readBotSkills(org, bot.id)),
      change: () =>
        Promise.reject(new Error("a seat's skills are not switched")),
      read: (skill) => taken(readSkillText(org, skill)),
    }),
    [org, bot.id],
  );
  return (
    <SkillsProvider env={env}>
      <BotSkillsTab port={port} bot={{ ...bot, about: "" }} seat />
    </SkillsProvider>
  );
}
