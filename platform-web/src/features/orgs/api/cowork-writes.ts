"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import { wordedRefusal } from "./cowork-refusal";
import type { RegistrationState } from "./registration-writes";

type Schemas = components["schemas"];

async function refused(): Promise<RegistrationState> {
  return {
    status: "error",
    message: translator(await readLocale())("cowork.refused"),
  };
}

async function send(
  org: string,
  method: "POST" | "PATCH" | "PUT" | "DELETE",
  path: string,
  body?: unknown,
): Promise<RegistrationState> {
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/cowork${path}`,
      z.unknown(),
      body === undefined
        ? { method }
        : {
            method,
            headers: { "content-type": "application/json" },
            body: JSON.stringify(body),
          },
    );
  } catch (error) {
    const key = wordedRefusal(error);
    const told = refusal(error);
    return key
      ? { ...told, message: translator(await readLocale())(key) }
      : told;
  }
  revalidatePath(`/console/orgs/${org}/cowork`, "layout");
  return { status: "done" };
}

const node = (id: string) => `/nodes/${encodeURIComponent(id)}`;

const Body = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  version: z.coerce.number().int().min(1),
  // A form posts a textarea's line breaks as CRLF; the body keeps LF,
  // as the desktop writes it.
  body: z
    .string()
    .max(131072)
    .transform((body) => body.replace(/\r\n?/g, "\n")),
});

/**
 * Saves a node's body over the version the form was drawn from, which
 * the platform merges into what others wrote since.
 */
export async function changeCoworkBody(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Body.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id, ...change } = parsed.data;
  return send(
    org,
    "PATCH",
    node(id),
    change satisfies Schemas["CoworkNodeChange"],
  );
}

const One = z.object({ org: z.string().min(1), id: z.string().min(1) });

async function one(
  formData: FormData,
  act: (org: string, id: string) => Promise<RegistrationState>,
): Promise<RegistrationState> {
  const parsed = One.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  return act(parsed.data.org, parsed.data.id);
}

/** Pins a node to the top of the organization's tree (ADR-0288). */
export async function pinCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) => send(org, "PUT", `${node(id)}/pin`));
}

/** Takes a node's pin off. */
export async function unpinCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) => send(org, "DELETE", `${node(id)}/pin`));
}

/** Brings a page and what went to the trash with it back. */
export async function restoreCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) =>
    send(org, "POST", `/pages/${encodeURIComponent(id)}/restore`),
  );
}

/** Deletes a page in the trash, with what it holds, for good. */
export async function purgeCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) => send(org, "POST", `${node(id)}/purge`));
}
