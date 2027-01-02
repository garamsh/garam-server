"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import { slackChannelPath, SlackChannelParser } from "./slack-channels";

/** What a change of a Slack channel's bots has to show. */
export type SlackChannelState =
  | { status: "idle" }
  | { status: "saved" }
  | { status: "error"; message: string };

const Channel = z.object({
  org: z.string().min(1),
  channel: z.string().min(1),
});

const ChannelBot = Channel.extend({ bot: z.string().min(1) });

// Empty is a call that names no bot being answered by none.
const Unnamed = Channel.extend({ bot: z.string() });

const REASONS = [
  "slack_channel_not_found",
  "slack_channel_shared",
  "slack_not_given",
  "slack_bot_on_computer",
] as const;

async function write(
  { org }: z.infer<typeof Channel>,
  send: () => Promise<unknown>,
): Promise<SlackChannelState> {
  try {
    await send();
  } catch (error) {
    const reason =
      error instanceof GaramApiError
        ? REASONS.find((known) => known === error.reason?.code)
        : undefined;
    if (!reason) return refusal(error);
    const t = translator(await readLocale());
    return { status: "error", message: t(`slackChannels.${reason}`) };
  }
  // Its own page, and a bot's, which counts the channels it has.
  revalidatePath(`/console/orgs/${org}`, "layout");
  return { status: "saved" };
}

function channelPath({ org, channel }: z.infer<typeof Channel>): string {
  return `${slackChannelPath(org)}/${encodeURIComponent(channel)}`;
}

/** Lets a bot, named by its slug, be called in a channel. */
export async function giveSlackChannel(
  _state: SlackChannelState,
  formData: FormData,
): Promise<SlackChannelState> {
  const parsed = ChannelBot.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  const of = parsed.data;
  return write(of, () =>
    garamFetchAuthenticated(
      `${channelPath(of)}/bots/${encodeURIComponent(of.bot)}`,
      SlackChannelParser,
      { method: "PUT" },
    ),
  );
}

/** Takes a channel from a bot, named by its slug. */
export async function takeSlackChannel(
  _state: SlackChannelState,
  formData: FormData,
): Promise<SlackChannelState> {
  const parsed = ChannelBot.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  const of = parsed.data;
  return write(of, () =>
    garamFetchAuthenticated(
      `${channelPath(of)}/bots/${encodeURIComponent(of.bot)}`,
      z.unknown(),
      { method: "DELETE" },
    ),
  );
}

/** Picks who answers a call that names no bot, by its GRN, or nobody. */
export async function setSlackChannelUnnamed(
  _state: SlackChannelState,
  formData: FormData,
): Promise<SlackChannelState> {
  const parsed = Unnamed.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "idle" };
  const of = parsed.data;
  return write(of, () =>
    garamFetchAuthenticated(`${channelPath(of)}/unnamed`, SlackChannelParser, {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(
        (of.bot
          ? { bot: of.bot }
          : {}) satisfies components["schemas"]["SlackChannelUnnamed"],
      ),
    }),
  );
}
