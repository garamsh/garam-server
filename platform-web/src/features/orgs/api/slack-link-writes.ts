"use server";

import { redirect } from "next/navigation";
import { z } from "zod";

import { getSession } from "@/features/auth";
import { garamFetchAuthenticated, parserFor, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath } from "./orgs";

/**
 * What the button that links an account has to show. A start that garam
 * answers leaves the console for Slack's sign-in.
 */
export type StartSlackLinkState =
  | { status: "idle" }
  // The browser signed in as somebody else since the page was drawn.
  | { status: "changed" }
  | { status: "error"; message: string };

const StartSchema = z.object({
  org: z.string().min(1),
  shown: z.string().min(1),
});

const StartParser = parserFor<components["schemas"]["SlackLinkStart"]>()(
  z.object({ authorizationUrl: z.string() }),
);

/**
 * Starts linking the Slack account of the person the page was drawn for,
 * and sends the browser to Slack's sign-in. Slack sends it back to garam,
 * which sends it on to this page with how it ended.
 */
export async function startSlackLink(
  _state: StartSlackLinkState,
  formData: FormData,
): Promise<StartSlackLinkState> {
  const parsed = StartSchema.safeParse({
    org: formData.get("org"),
    shown: formData.get("shown"),
  });
  if (!parsed.success) return { status: "idle" };
  const { org, shown } = parsed.data;
  let signIn: URL;
  try {
    const session = await getSession();
    if (session.status === "signed-in" && session.user.grn !== shown) {
      return { status: "changed" };
    }
    const { authorizationUrl } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/slack/link`,
      StartParser,
      { method: "POST" },
    );
    signIn = new URL(authorizationUrl);
  } catch (error) {
    return refusal(error);
  }
  redirect(signIn.toString());
}
