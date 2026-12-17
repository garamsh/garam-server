"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, parserFor, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

type Schemas = components["schemas"];

/** What the mail form has to show: nothing yet, a refusal, or how many it reached. */
export type OrgMailState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "done"; recipients: number };

const Draft = z.object({
  org: z.string().min(1),
  subject: z.string().trim().min(1).max(200),
  body: z.string().trim().min(1).max(32768),
});

const SentParser = parserFor<Schemas["OrgMailSent"]>()(
  z.object({
    id: z.string(),
    subject: z.string(),
    sentAt: z.string(),
    recipients: z.number().int(),
  }),
);

/**
 * Sends one mail to every member of the organization (`iam:mail.send`,
 * an administrator's). The organization's server decides, and its
 * refusal is said as it answered.
 */
export async function sendOrgMail(
  _state: OrgMailState,
  formData: FormData,
): Promise<OrgMailState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) {
    return {
      status: "error",
      message: translator(await readLocale())("admin.overview.mailRefused"),
    };
  }
  const { org, subject, body } = parsed.data;
  let sent: Schemas["OrgMailSent"];
  try {
    sent = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/mail`,
      SentParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          subject,
          body,
        } satisfies Schemas["OrgMailBody"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/overview`);
  return { status: "done", recipients: sent.recipients };
}
