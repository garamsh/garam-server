"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import type { RegistrationState } from "./registration-writes";

type Schemas = components["schemas"];

const Report = z.object({
  org: z.string().min(1),
  status: z.enum(["online", "away", "offline"]),
});

/**
 * Reports the caller's own status in an organization. A report that is
 * refused or never answered says nothing: the status simply ages to
 * offline, which is what the caller's silence means, and the next
 * report sets it right.
 */
export async function reportPresence(
  org: string,
  status: Schemas["PresenceStatus"],
): Promise<void> {
  const parsed = Report.safeParse({ org, status });
  if (!parsed.success) return;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(parsed.data.org)}/presence`,
      z.unknown(),
      {
        method: "PUT",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          status: parsed.data.status,
        } satisfies Schemas["PresenceReport"]),
      },
    );
  } catch {
    return;
  }
}

const Draft = z.object({
  org: z.string().min(1),
  assignee: z.string().min(1),
  title: z.string().trim().min(1).max(200),
  context: z.string().trim().max(200).optional(),
});

/** Everywhere a participant's work is shown: People, agents and registered bots. */
function revalidateWork(org: string) {
  for (const place of ["people", "agents", "registered-bots"]) {
    revalidatePath(`/console/orgs/${org}/${place}`, "layout");
  }
}

/** Gives work to a member or a bot. */
export async function giveWork(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) {
    return {
      status: "error",
      message: translator(await readLocale())("people.work.refused"),
    };
  }
  const { org, assignee, title, context } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/work-items`,
      z.unknown(),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          assignee,
          title,
          ...(context ? { context } : {}),
        } satisfies Schemas["WorkDraft"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidateWork(org);
  return { status: "done" };
}

const Change = z.object({
  org: z.string().min(1),
  item: z.string().min(1),
  state: z.enum(["working", "waiting", "done"]),
});

/** Moves a work item to another state. */
export async function changeWorkItem(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Change.safeParse(Object.fromEntries(formData));
  if (!parsed.success) {
    return {
      status: "error",
      message: translator(await readLocale())("people.work.refused"),
    };
  }
  const { org, item, state } = parsed.data;
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/work-items/${encodeURIComponent(item)}`,
      z.unknown(),
      {
        method: "PATCH",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ state } satisfies Schemas["WorkChange"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidateWork(org);
  return { status: "done" };
}
