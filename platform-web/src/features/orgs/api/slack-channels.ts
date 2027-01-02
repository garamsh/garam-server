import { z } from "zod";

import { GaramApiError, garamFetchEveryPage, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { GrnParser, orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A channel of the organization's Slack and the bots called in it (ADR-0478). */
export type SlackChannel = components["schemas"]["SlackChannel"];

export const SlackChannelParser = parserFor<SlackChannel>()(
  z.object({
    id: z.string(),
    channel: z.object({ private: z.boolean(), name: z.string().optional() }),
    bots: z.array(
      z.object({
        bot: z.object({
          id: GrnParser,
          name: z.string(),
          bot: z.boolean(),
          look: z
            .object({
              color: z.string(),
              head: z.string().optional(),
              face: z.string().optional(),
              tool: z.string().optional(),
            })
            .optional(),
        }),
        mayChange: z.boolean(),
        unusable: z.string().optional(),
      }),
    ),
    unnamed: z.string().optional(),
    mayGive: z.boolean(),
    whyNot: z.string().optional(),
  }),
);

const SlackChannelListParser = parserFor<
  components["schemas"]["SlackChannelList"]
>()(
  z.object({
    channels: z.array(SlackChannelParser),
    nextPageToken: z.string().optional(),
  }),
);

/** The address of the organization's Slack channels. */
export function slackChannelPath(org: string): string {
  return `/orgs/${orgPath(org)}/slack/channels`;
}

/**
 * Every channel garam's Slack app was invited to, or with `bot`, a GRN,
 * those that bot was given. An organization that connected no workspace
 * is a state of its own.
 */
export async function listSlackChannels(
  org: string,
  bot?: string,
): Promise<RefusableRead<SlackChannel[]> | { status: "unconnected" }> {
  const of = bot === undefined ? "" : `?bot=${encodeURIComponent(bot)}`;
  try {
    return await refusableRead(
      garamFetchEveryPage(
        `${slackChannelPath(org)}${of}`,
        SlackChannelListParser,
        (page) => page.channels,
      ),
    );
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "slack_not_connected"
    ) {
      return { status: "unconnected" };
    }
    throw error;
  }
}
