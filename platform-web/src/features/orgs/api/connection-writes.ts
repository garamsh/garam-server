"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { z } from "zod";

import { garamFetchAuthenticated, parserFor, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { ConnectionParser } from "./connections";
import { orgPath } from "./orgs";

// A connection's name, as the API takes it.
const NAME = /^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$/;

/**
 * What a connect form has to show: nothing yet, a form filled short of
 * what the API takes, or a refusal. A connect that garam answers leaves
 * the console for the app's own consent page.
 */
export type StartConnectionState =
  | { status: "idle" }
  | { status: "invalid" }
  | { status: "error"; message: string };

const StartSchema = z.object({
  org: z.string().min(1),
  name: z.string().trim().regex(NAME),
  provider: z.string().min(1),
});

const AuthorizationParser = parserFor<
  components["schemas"]["ConnectionAuthorization"]
>()(z.object({ authorizationUrl: z.string() }));

// Asks garam for the consent page of the app the form names.
async function authorize(
  formData: FormData,
): Promise<StartConnectionState | { status: "consent"; url: string }> {
  const parsed = StartSchema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
    provider: formData.get("provider"),
  });
  if (!parsed.success) return { status: "invalid" };
  const { org, name, provider } = parsed.data;
  let authorization: URL;
  try {
    const { authorizationUrl } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/connections`,
      AuthorizationParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          name,
          provider,
        } satisfies components["schemas"]["ConnectionStart"]),
      },
    );
    authorization = new URL(authorizationUrl);
  } catch (error) {
    return refusal(error);
  }
  // garam takes only https endpoints from its providers file; anything
  // else is not followed.
  if (authorization.protocol !== "https:") {
    return {
      status: "error",
      message: "garam answered no consent page to go to.",
    };
  }
  return { status: "consent", url: authorization.toString() };
}

/**
 * Starts connecting an app, or connecting one again under the name it
 * has, and sends the browser to the app's consent page. The app sends
 * it back to garam, which seals the grant and sends it on to the
 * connections page (ADR-0342).
 */
export async function startConnection(
  _state: StartConnectionState,
  formData: FormData,
): Promise<StartConnectionState> {
  const answered = await authorize(formData);
  if (answered.status !== "consent") return answered;
  redirect(answered.url);
}

/**
 * `startConnection` for a page that stays: the consent page's address is
 * answered, to be opened beside it.
 */
export async function beginConnection(
  _state: BeginConnectionState,
  formData: FormData,
): Promise<BeginConnectionState> {
  return authorize(formData);
}

export type BeginConnectionState =
  StartConnectionState | { status: "consent"; url: string };

/** What a disconnect or an allow-list control has to show. */
export type ConnectionWriteState =
  | { status: "idle" }
  | { status: "saved" }
  | { status: "error"; message: string };

const DeleteSchema = z.object({
  org: z.string().min(1),
  name: z.string().regex(NAME),
});

/**
 * Disconnects an app: garam asks the app to revoke the grant and drops
 * what it kept of it, so no bot is given its token again.
 */
export async function deleteConnection(
  _state: ConnectionWriteState,
  formData: FormData,
): Promise<ConnectionWriteState> {
  const parsed = DeleteSchema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
  });
  if (!parsed.success) return { status: "idle" };
  const { org, name } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/connections/${encodeURIComponent(name)}`,
      z.unknown(),
      { method: "DELETE" },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/connectors`);
  return { status: "idle" };
}

const AllowListSchema = z.object({
  org: z.string().min(1),
  name: z.string().regex(NAME),
  allBots: z.boolean(),
  bots: z.array(z.string().min(1)).max(100),
});

/**
 * Replaces which bots may be given the connection's access token:
 * every bot of the organization, or the ones chosen. A connection
 * starts with none (ADR-0342).
 */
export async function putConnectionAllowList(
  _state: ConnectionWriteState,
  formData: FormData,
): Promise<ConnectionWriteState> {
  const allBots = formData.get("scope") === "all";
  const parsed = AllowListSchema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
    allBots,
    bots: allBots ? [] : formData.getAll("bot"),
  });
  if (!parsed.success) return { status: "idle" };
  const { org, name, bots } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/connections/${encodeURIComponent(name)}/allow-list`,
      ConnectionParser,
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          allBots,
          bots,
        } satisfies components["schemas"]["ConnectionAllowList"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/connectors`);
  return { status: "saved" };
}
