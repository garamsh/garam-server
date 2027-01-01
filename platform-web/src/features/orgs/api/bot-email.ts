import { z } from "zod";

import {
  garamFetchAuthenticated,
  garamFetchEveryPage,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { botPath, held } from "./bot-connections";
import { EmailDomainParser, mailRead } from "./email-domains";
import { orgPath } from "./orgs";

/** Whether a bot has mail, and its settings (ADR-0476). */
export type BotEmail = components["schemas"]["BotEmail"];
/** A bot whose mail nobody is responsible for. */
export type UnownedEmail = components["schemas"]["UnownedEmail"];
type UnownedEmailPage = components["schemas"]["UnownedEmailPage"];

const PartyParser = z.object({ grn: z.string(), name: z.string().optional() });

// What a kind or a value is called may be a later release's.
const any = (value: unknown) => typeof value === "string";

const AddressParser = z.object({
  id: z.string(),
  address: z.string(),
  kind: z.custom<components["schemas"]["EmailAddress"]["kind"]>(any).optional(),
});

export const BotEmailParser = parserFor<BotEmail>()(
  z.object({
    on: z.boolean(),
    available: z.boolean().optional(),
    value: z.custom<BotEmail["value"]>(any).optional(),
    addresses: z.array(AddressParser).optional(),
    responsible: PartyParser.optional(),
    readers: z.array(PartyParser).optional(),
    mayRead: z.boolean().optional(),
    mayConfigure: z.boolean().optional(),
    version: z.number().optional(),
    domains: z.array(EmailDomainParser).optional(),
    sendingStopped: z.boolean().optional(),
  }),
);

const UnownedEmailPageParser = parserFor<UnownedEmailPage>()(
  z.object({
    bots: z.array(
      z.object({
        bot: PartyParser,
        addresses: z.array(AddressParser).optional(),
        threads: z.number().optional(),
      }),
    ),
    nextPageToken: z.string().optional(),
  }),
);

/** A bot's mail, as far as the caller may see it. */
export function getBotEmail(org: string, bot: string) {
  return mailRead(
    garamFetchAuthenticated(`${botPath(org, bot)}/email`, BotEmailParser),
    held,
  );
}

/**
 * The bots whose mail nobody is responsible for; takes
 * `iam:email-domain.manage`.
 */
export function lookupUnownedEmail(org: string) {
  return mailRead(
    garamFetchEveryPage(
      `/orgs/${orgPath(org)}/unowned-email`,
      UnownedEmailPageParser,
      (page) => page.bots,
    ),
  );
}
