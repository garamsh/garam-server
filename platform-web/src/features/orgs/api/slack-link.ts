import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * The person's own Slack account in the organization's workspace, and how
 * their last try to link one went (ADR-0478 decision 5).
 */
export type SlackLink = components["schemas"]["SlackLink"];

const SlackLinkParser = parserFor<SlackLink>()(
  z.object({
    connected: z.boolean(),
    linked: z.object({ name: z.string(), at: z.string() }).optional(),
    lastTry: z
      .object({
        id: z.string(),
        startedAt: z.string(),
        state: z.enum(["waiting", "linked", "failed"]),
        reason: z.string().optional(),
      })
      .optional(),
  }),
);

/** The signed-in person's own link, and nobody else's. */
export function getMySlackLink(org: string): Promise<RefusableRead<SlackLink>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/slack/link`,
      SlackLinkParser,
    ),
  );
}
