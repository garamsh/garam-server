import { z } from "zod";

import {
  GaramApiError,
  garamFetchAuthenticated,
  garamFetchEveryPage,
  parserFor,
} from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** A domain the organization's bots have mail at (ADR-0476). */
export type EmailDomain = components["schemas"]["EmailDomain"];
/** A record to write in a domain's DNS, and what was found of it. */
export type EmailRecord = components["schemas"]["EmailRecord"];
type EmailDomainPage = components["schemas"]["EmailDomainPage"];

// None of these lists is closed: a page of an older release says a value
// added later in general terms.
const any = (value: unknown) => typeof value === "string";

const EmailRecordParser = parserFor<EmailRecord>()(
  z.object({
    type: z.string(),
    name: z.string(),
    value: z.string(),
    priority: z.number().optional(),
    purpose: z.custom<EmailRecord["purpose"]>(any).optional(),
    found: z.custom<EmailRecord["found"]>(any).optional(),
    seen: z.array(z.string()).optional(),
  }),
);

export const EmailDomainParser = parserFor<EmailDomain>()(
  z.object({
    id: z.string(),
    name: z.string(),
    state: z.custom<EmailDomain["state"]>(any),
    receives: z.boolean().optional(),
    records: z.array(EmailRecordParser).optional(),
    bots: z
      .array(z.object({ grn: z.string(), name: z.string().optional() }))
      .optional(),
    botCount: z.number().optional(),
    blockedBy: z.custom<EmailDomain["blockedBy"]>(any).optional(),
    lookedAt: z.string().optional(),
    changedAt: z.string().optional(),
    endsAt: z.string().optional(),
  }),
);

const EmailDomainPageParser = parserFor<EmailDomainPage>()(
  z.object({
    domains: z.array(EmailDomainParser),
    sendingStopped: z.boolean().optional(),
    nextPageToken: z.string().optional(),
  }),
);

/** The path of an organization's email domains, or of one of them. */
export function emailDomainPath(org: string, id?: string): string {
  const all = `/orgs/${orgPath(org)}/email-domains`;
  return id === undefined ? all : `${all}/${encodeURIComponent(id)}`;
}

/** What a read of bots' mail answers: a garam may have no mail at all. */
export type MailRead<T> = RefusableRead<T> | { status: "unconfigured" };

/**
 * `read`, whose refusals `settle` answers, with a garam that has no mail
 * service as a state of its own.
 */
export async function mailRead<T, S = RefusableRead<T>>(
  read: Promise<T>,
  settle: (read: Promise<T>) => Promise<S | RefusableRead<T>> = refusableRead,
): Promise<S | MailRead<T>> {
  try {
    return await settle(read);
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "email_unconfigured"
    ) {
      return { status: "unconfigured" };
    }
    throw error;
  }
}

/** An organization's email domains, and whether garam stopped its sending. */
export type EmailDomains = { domains: EmailDomain[]; sendingStopped: boolean };

/** Every email domain of an organization, the newest first. */
export function lookupEmailDomains(
  org: string,
): Promise<MailRead<EmailDomains>> {
  let sendingStopped = false;
  return mailRead(
    garamFetchEveryPage(emailDomainPath(org), EmailDomainPageParser, (page) => {
      sendingStopped ||= page.sendingStopped ?? false;
      return page.domains;
    }).then((domains) => ({ domains, sendingStopped })),
  );
}

/** One email domain, with its records and the bots that have an address. */
export function getEmailDomain(
  org: string,
  id: string,
): Promise<MailRead<EmailDomain>> {
  return mailRead(
    garamFetchAuthenticated(emailDomainPath(org, id), EmailDomainParser),
  );
}
