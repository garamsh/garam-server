"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { addGroupMember } from "./add-group-member";
import { ConnectionParser, listConnections } from "./connections";
import { orgPath } from "./orgs";

/** What a new bot was to be given and was not. */
export type BotParts = { connections: string[]; team?: string };

const Schema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
  connections: z.array(z.string().min(1)).max(32),
  team: z.string().min(1).optional(),
});

/**
 * Gives a bot what a person selected for it, and nothing else: its
 * place in each selected connection's allow list, and in one team. Both
 * calls ask garam's own permission for the caller. Answers what could
 * not be given, so that it can be asked again; the bot itself is not
 * made again.
 */
export async function giveBotParts(formData: FormData): Promise<BotParts> {
  const parsed = Schema.parse({
    org: formData.get("org"),
    bot: formData.get("bot"),
    connections: formData.getAll("connection"),
    team: formData.get("team") || undefined,
  });
  const { org, bot, connections, team } = parsed;
  const grn = `grn:${org}/iam/bot/${bot}`;
  const missing: BotParts = { connections: [] };

  if (connections.length > 0) {
    // The list is replaced whole, so the one garam holds now is what the
    // bot is added to.
    const held = await listConnections(org);
    for (const name of connections) {
      const connection =
        held.status === "ok"
          ? held.data.find((one) => one.name === name)
          : undefined;
      if (!connection) {
        missing.connections.push(name);
        continue;
      }
      const { allBots, bots } = connection.allowList;
      if (allBots || bots.includes(grn)) continue;
      try {
        await garamFetchAuthenticated(
          `/orgs/${orgPath(org)}/connections/${encodeURIComponent(name)}/allow-list`,
          ConnectionParser,
          {
            method: "PUT",
            headers: { "content-type": "application/json" },
            body: JSON.stringify({
              allBots: false,
              bots: [...bots, grn],
            } satisfies components["schemas"]["ConnectionAllowList"]),
          },
        );
      } catch (error) {
        console.error(error);
        missing.connections.push(name);
      }
    }
    revalidatePath(`/console/orgs/${org}/connectors`);
  }

  if (team) {
    const member = new FormData();
    member.set("org", org);
    member.set("group", team);
    member.set("member", grn);
    const added = await addGroupMember({ status: "idle" }, member);
    if (added.status === "error") missing.team = team;
  }
  return missing;
}
