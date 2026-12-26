"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { connectorServesHub } from "./apps";
import { DeclarationParser, declarationPath } from "./declaration";
import { withTaskTool } from "./task-tool";

/**
 * What the settings form has to show: nothing yet, a form filled short
 * of what a Bot takes, a declaration someone else wrote since it was
 * shown, a refusal, or the change saved.
 */
export type EditBotState =
  | { status: "idle" }
  | { status: "invalid" }
  | { status: "conflict" }
  | { status: "error"; message: string }
  | { status: "saved" };

const LABEL = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/;
// A model in the harness's own words (MODEL-1).
const MODEL = /^[A-Za-z0-9][A-Za-z0-9._:/[\]-]*$/;

const Schema = z.object({
  org: z.string().min(1),
  bot: z.string().min(1),
  installation: z.string().min(1),
  instance: z.string().min(1),
  generation: z.coerce.number().int().positive(),
  harness: z.string().max(63).regex(LABEL),
  model: z.union([z.literal(""), z.string().trim().max(128).regex(MODEL)]),
  auth: z.enum(["apiKey", "subscription"]),
  accounts: z.array(z.string().max(63).regex(LABEL)).max(16),
});

const Members = z.record(z.string(), z.unknown());

/**
 * Writes the next generation of a bot's declaration with
 * `putInstanceDeclaration`: the object as garam holds it now, with its
 * engine, sign-in, model and accounts replaced and the task tools
 * added where it lacks them, so every other member goes back as it was.
 * Where the generation is no longer the one the
 * form showed, nothing is written. The write carries no precondition,
 * so one landing between this read and it is not seen.
 *
 * An API key may be a paid one (garam-bot ADR 0097 decision 4). A bot
 * turned from a key to a subscription drops the model routes and the
 * paid keys that went with the key.
 */
export async function editBot(
  _state: EditBotState,
  formData: FormData,
): Promise<EditBotState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    bot: formData.get("bot"),
    installation: formData.get("installation"),
    instance: formData.get("instance"),
    generation: formData.get("generation"),
    harness: formData.get("harness"),
    model: formData.get("model") ?? "",
    auth: formData.get("auth"),
    accounts: formData
      .getAll("account")
      .flatMap((value) => String(value).split(/[\s,]+/))
      .filter((account) => account !== ""),
  });
  if (!parsed.success) return { status: "invalid" };
  const { org, bot, installation, instance, generation } = parsed.data;
  const { harness, model, auth, accounts } = parsed.data;
  const path = declarationPath(org, installation, instance, bot);
  try {
    const current = await garamFetchAuthenticated(path, DeclarationParser);
    if (current.generation !== generation) return { status: "conflict" };
    const spec = Members.parse(current.object.spec);
    const agent = { ...Members.parse(spec.agent ?? {}) };
    const usedKey = agent.auth !== "subscription";
    // The workers' model is named in the engine's own words.
    if ((agent.harness ?? "claude-code") !== harness) delete agent.workerModel;
    agent.harness = harness;
    agent.auth = auth;
    if (model === "") delete agent.model;
    else agent.model = model;
    if (auth === "apiKey") {
      agent.paidKeys = true;
      if (accounts.length === 0) delete agent.accounts;
      else agent.accounts = [...new Set(accounts)];
    } else if (usedKey) {
      delete agent.paidKeys;
      delete agent.accounts;
    }
    const served = await connectorServesHub(org, installation, instance);
    await garamFetchAuthenticated(path, z.unknown(), {
      method: "PUT",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        object: {
          ...current.object,
          spec: {
            ...spec,
            agent,
            ...(served ? {} : { permissions: withTaskTool(spec.permissions) }),
          },
        },
      } satisfies components["schemas"]["DeclarationWrite"]),
    });
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/agents/${bot}`);
  return { status: "saved" };
}
