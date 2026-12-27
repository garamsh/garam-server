"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { botRefusal } from "./bot-refusal";
import { DeclarationParser, declarationPath } from "./declaration";
import { isGaramTool } from "./task-tool";

/**
 * What the dialog removing a tool has to show: nothing yet, a
 * declaration someone else wrote since it was shown, a request this
 * console does not make, a refusal, or the tool removed.
 */
export type RemoveBotToolState =
  | { status: "idle" }
  | { status: "conflict" }
  | { status: "invalid" }
  | { status: "error"; message: string }
  | { status: "removed" };

const Schema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
  installation: z.string().min(1),
  instance: z.string().min(1),
  generation: z.coerce.number().int().positive(),
  tool: z.string().min(1),
});

const Members = z.record(z.string(), z.unknown());
const Tools = z.array(z.looseObject({ name: z.string() }));
const Secrets = z.array(z.unknown());

/**
 * Writes the next generation of a bot's declaration without one tool,
 * and without the Secret key that only that tool took. Every other
 * member goes back as it was, and nothing is written where the
 * generation is no longer the one shown, as `editBot` does. The garam
 * tool is not removed. A Secret's value is the cluster's and stays.
 */
export async function removeBotTool(
  _state: RemoveBotToolState,
  formData: FormData,
): Promise<RemoveBotToolState> {
  const parsed = Schema.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return { status: "invalid" };
  const { org, bot, installation, instance, generation, tool } = parsed.data;
  const path = declarationPath(org, installation, instance, bot);
  try {
    const current = await garamFetchAuthenticated(path, DeclarationParser);
    if (current.generation !== generation) return { status: "conflict" };
    const spec = Members.parse(current.object.spec);
    const permissions = { ...Members.parse(spec.permissions ?? {}) };
    const tools = Tools.parse(permissions.tools ?? []);
    const removed = tools.find((t) => t.name === tool);
    if (removed === undefined || isGaramTool(removed))
      return { status: "invalid" };
    const rest = tools.filter((t) => t !== removed);
    if (rest.length === 0) delete permissions.tools;
    else permissions.tools = rest;
    const { secretRef } = removed;
    if (
      secretRef !== undefined &&
      !rest.some((t) => t.secretRef === secretRef)
    ) {
      const secrets = Secrets.parse(permissions.secrets ?? []).filter(
        (s) => s !== secretRef,
      );
      if (secrets.length === 0) delete permissions.secrets;
      else permissions.secrets = secrets;
    }
    const next = { ...spec, permissions };
    await garamFetchAuthenticated(path, z.unknown(), {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        object: {
          ...current.object,
          spec:
            Object.keys(permissions).length === 0
              ? { ...next, permissions: undefined }
              : next,
        },
      } satisfies components["schemas"]["DeclarationWrite"]),
    });
  } catch (error) {
    return botRefusal(error);
  }
  revalidatePath(`/console/orgs/${org}/agents/${bot}`);
  return { status: "removed" };
}
