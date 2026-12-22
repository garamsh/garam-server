"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import type { RegistrationState } from "./registration-writes";

type Schemas = components["schemas"];

async function refused(): Promise<RegistrationState> {
  return {
    status: "error",
    message: translator(await readLocale())("cowork.refused"),
  };
}

async function send(
  path: string,
  method: "POST" | "PATCH" | "PUT" | "DELETE",
  revalidate: string,
  body?: unknown,
): Promise<RegistrationState> {
  try {
    await garamFetchAuthenticated(
      path,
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
    return refusal(error);
  }
  revalidatePath(revalidate, "layout");
  return { status: "done" };
}

const sharedPath = (share: string) =>
  `/me/cowork/shared/${encodeURIComponent(share)}`;

const SharedChange = z.object({
  share: z.string().min(1),
  body: z.string().max(131072),
  version: z.coerce.number().int().min(1),
});

/**
 * Changes the body of a page shared with the signed-in person to edit,
 * over the version the dialog was drawn from.
 */
export async function changeSharedPage(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = SharedChange.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { share, body, version } = parsed.data;
  return send(sharedPath(share), "PATCH", "/console/shared", {
    body,
    version,
  } satisfies Schemas["CoworkSharedChange"]);
}
