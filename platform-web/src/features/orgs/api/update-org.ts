"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { isBotHost, MAX_BOT_HOSTS } from "@/lib/bot-hosts";
import { OrganizationParser } from "./orgs";

/**
 * What the rename form has to show: nothing yet, a refusal, or the name
 * saved.
 */
export type UpdateOrgState =
  | { status: "idle" }
  | { status: "error"; message: string }
  | { status: "saved"; name: string };

const Schema = z.object({
  org: z.string().min(1),
  name: z.string().trim().min(1),
});

/**
 * Renames the organization. The identifier is in the path and not the
 * body, so every GRN under the organization stays as it was.
 */
export async function updateOrg(
  _state: UpdateOrgState,
  formData: FormData,
): Promise<UpdateOrgState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    name: formData.get("name"),
  });
  if (!parsed.success) {
    return { status: "error", message: "Give the organization a name." };
  }

  const { org, name } = parsed.data;
  let saved: string;
  try {
    ({ name: saved } = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}`,
      OrganizationParser,
      {
        method: "PATCH",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          name,
        } satisfies components["schemas"]["OrganizationPatch"]),
      },
    ));
  } catch (error) {
    return refusal(error);
  }

  // The shell names the organization on every console page: the
  // sidebar and the palette both read it.
  revalidatePath("/console", "layout");
  return { status: "saved", name: saved };
}

export type SetErrandsState =
  { status: "saved" } | { status: "error"; message: string };

/**
 * Turns on or off whether members may give their own bots the tasks
 * assigned to them (ADR-0398 decision 17).
 */
export async function setOrgErrands(
  org: string,
  on: boolean,
): Promise<SetErrandsState> {
  if (typeof org !== "string" || !org || typeof on !== "boolean") {
    return { status: "error", message: "Say on or off." };
  }
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}`,
      OrganizationParser,
      {
        method: "PATCH",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          errands: on,
        } satisfies components["schemas"]["OrganizationPatch"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}`, "layout");
  return { status: "saved" };
}

export type SetBotReachState =
  { status: "saved" } | { status: "error"; message: string };

const BotReachSchema = z.object({
  org: z.string().min(1),
  botInternet: z.enum(["open", "listed"]),
  botHosts: z.array(z.string().refine(isBotHost)).max(MAX_BOT_HOSTS).optional(),
});

/**
 * Sets where the organization's bots on its clusters may go (ADR-0442
 * decision 11). A list sent takes the place of the one before; none
 * sent leaves it.
 */
export async function setOrgBotReach(
  org: string,
  botInternet: "open" | "listed",
  botHosts?: string[],
): Promise<SetBotReachState> {
  const parsed = BotReachSchema.safeParse({ org, botInternet, botHosts });
  if (!parsed.success) {
    return { status: "error", message: "Each address is a domain name." };
  }
  const { org: of, ...patch } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(of)}`,
      OrganizationParser,
      {
        method: "PATCH",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(
          patch satisfies components["schemas"]["OrganizationPatch"],
        ),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${of}`, "layout");
  return { status: "saved" };
}
