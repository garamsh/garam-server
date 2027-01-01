"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { EmailDomainParser, emailDomainPath } from "./email-domains";

/**
 * What the form that connects a domain has to show: nothing yet, or a
 * refusal of the name it asked for, with garam's code of it where one
 * was given.
 */
export type ConnectEmailDomainState =
  | { status: "idle" }
  | { status: "error"; message: string; reason?: string; name?: string };

/** What checking or removing a domain has to show. */
export type EmailDomainWriteState =
  | { status: "idle" }
  | { status: "done" }
  | { status: "error"; message: string; reason?: string };

// What garam says of a refusal, for a screen that words it itself.
function refused(error: unknown) {
  return {
    ...refusal(error),
    reason: error instanceof GaramApiError ? error.reason?.code : undefined,
  };
}

const ConnectSchema = z.object({
  org: z.string().min(1),
  name: z.string().trim().min(1),
});

/**
 * Starts connecting a domain that bots receive and send mail at, and
 * goes to its page, which lists the records to write.
 */
export async function connectEmailDomain(
  _state: ConnectEmailDomainState,
  formData: FormData,
): Promise<ConnectEmailDomainState> {
  const parsed = ConnectSchema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
  });
  if (!parsed.success) return { status: "idle" };
  const { org, name } = parsed.data;
  let id: string;
  try {
    ({ id } = await garamFetchAuthenticated(
      emailDomainPath(org),
      EmailDomainParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          name,
          receives: true,
        } satisfies components["schemas"]["EmailDomainRequest"]),
      },
    ));
  } catch (error) {
    return { ...refused(error), name };
  }
  revalidatePath(`/console/orgs/${org}/connectors`, "layout");
  redirect(
    `/console/orgs/${org}/connectors/mail-domains/${encodeURIComponent(id)}`,
  );
}

const DomainSchema = z.object({
  org: z.string().min(1),
  domain: z.string().min(1),
});

const domainOf = (formData: FormData) =>
  DomainSchema.safeParse({
    org: formData.get("org"),
    domain: formData.get("domain"),
  });

/** Has garam look at a domain's records now. */
export async function checkEmailDomain(
  _state: EmailDomainWriteState,
  formData: FormData,
): Promise<EmailDomainWriteState> {
  const parsed = domainOf(formData);
  if (!parsed.success) return { status: "idle" };
  const { org, domain } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `${emailDomainPath(org, domain)}/check`,
      EmailDomainParser,
      { method: "POST" },
    );
  } catch (error) {
    return refused(error);
  }
  revalidatePath(`/console/orgs/${org}/connectors`, "layout");
  return { status: "done" };
}

/**
 * Ends a domain's connection. The bots' addresses on it stop and the
 * mail they received stays.
 */
export async function removeEmailDomain(
  _state: EmailDomainWriteState,
  formData: FormData,
): Promise<EmailDomainWriteState> {
  const parsed = domainOf(formData);
  if (!parsed.success) return { status: "idle" };
  const { org, domain } = parsed.data;
  try {
    await garamFetchAuthenticated(emailDomainPath(org, domain), z.unknown(), {
      method: "DELETE",
    });
  } catch (error) {
    return refused(error);
  }
  revalidatePath(`/console/orgs/${org}/connectors`, "layout");
  redirect(`/console/orgs/${org}/connectors#mail-domains`);
}
