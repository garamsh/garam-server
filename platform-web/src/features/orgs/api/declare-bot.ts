"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { connectorServesHub } from "./apps";
import { botRefusal } from "./bot-refusal";
import { orgPath } from "./orgs";
import { withTaskTool } from "./task-tool";

/**
 * What the bot form has to show: nothing yet, a form filled short of
 * what a Bot takes, the organization's cluster holding no model route
 * (409 `no_model_route`), another refusal, or the bot declared and
 * where it was placed.
 */
export type DeclareBotState =
  | { status: "idle" }
  | { status: "invalid" }
  | { status: "nameTaken" }
  | { status: "noModelRoute" }
  | { status: "error"; message: string }
  | {
      status: "declared";
      /** The bot's identifier: the declaration's. */
      id: string;
      name: string;
      installation: string;
      instance: string;
    };

// A Kubernetes name of one DNS label, as the Bot's name, its namespace
// and each account id are written (garam-bot declaration v1alpha1).
const LABEL = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/;
// A model in the harness's own words (MODEL-1).
const MODEL = /^[A-Za-z0-9][A-Za-z0-9._:/[\]-]*$/;

const Schema = z.object({
  org: z.string().min(1),
  installation: z.string().min(1),
  instance: z.string().min(1),
  namespace: z.string().trim().max(63).regex(LABEL),
  name: z.string().trim().max(63).regex(LABEL),
  role: z.string().trim().min(1).max(256),
  instructions: z.string().trim().max(65536),
  // Interface 1 lists no engine names, and garam's default may be one
  // this build does not know.
  harness: z.string().max(63).regex(LABEL),
  model: z.union([z.literal(""), z.string().trim().max(128).regex(MODEL)]),
  accounts: z.array(z.string().max(63).regex(LABEL)).max(16),
});

/**
 * Places a new Bot of the organization on an instance with
 * `createInstanceDeclaration`. The Bot reaches its model with an API
 * key, the model route its cluster holds, and may use a paid key
 * (garam-bot ADR 0097 decision 4, which lifts the 2026-12-08 rule that
 * a new bot keeps paid keys off for an organization's bot). Where the
 * organization's cluster has
 * no model route, garam refuses with `no_model_route`, said apart so
 * the form can say what to register first. The Bot has one workspace,
 * `main`, living as long as the bot. It names no size: the cluster's
 * default is taken, and the bot's settings change it.
 */
export async function declareBot(
  _state: DeclareBotState,
  formData: FormData,
): Promise<DeclareBotState> {
  const parsed = Schema.safeParse({
    org: formData.get("org"),
    installation: formData.get("installation"),
    instance: formData.get("instance"),
    namespace: formData.get("namespace"),
    name: formData.get("name"),
    role: formData.get("role"),
    instructions: formData.get("instructions") ?? "",
    harness: formData.get("harness"),
    model: formData.get("model") ?? "",
    accounts: formData
      .getAll("account")
      .flatMap((value) => String(value).split(/[\s,]+/))
      .filter((account) => account !== ""),
  });
  if (!parsed.success) return { status: "invalid" };
  const { org, installation, instance, namespace, name, role } = parsed.data;
  const { harness, model, accounts, instructions } = parsed.data;
  const served = await connectorServesHub(org, installation, instance);
  const object = {
    apiVersion: "bot.garam.sh/v1alpha1",
    kind: "Bot",
    metadata: { namespace, name },
    spec: {
      persona: { role, ...(instructions === "" ? {} : { instructions }) },
      agent: {
        harness,
        ...(model === "" ? {} : { model }),
        ...(accounts.length === 0 ? {} : { accounts }),
        auth: "apiKey",
        paidKeys: true,
      },
      ...(served ? {} : { permissions: withTaskTool(undefined) }),
      // The engine runs in the bot's workspace; a Bot with none runs
      // no engine and answers nothing.
      workspaces: [
        {
          name: "main",
          template: { lifetime: "Bot" },
        },
      ],
    },
  };
  let id: string;
  try {
    ({ id } = await garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/installations/${orgPath(installation)}/instances/${orgPath(instance)}/declarations`,
      z.object({ id: z.string() }),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          object,
        } satisfies components["schemas"]["DeclarationWrite"]),
      },
    ));
  } catch (error) {
    if (
      error instanceof GaramApiError &&
      error.reason?.code === "no_model_route"
    ) {
      return { status: "noModelRoute" };
    }
    // garam's one conflict with no reason of its own here: another live
    // bot of this place holds the name in this namespace.
    if (
      error instanceof GaramApiError &&
      error.status === 409 &&
      error.reason === undefined
    ) {
      return { status: "nameTaken" };
    }
    return botRefusal(error);
  }
  // The clusters' list counts each cluster's bots.
  revalidatePath(`/console/orgs/${org}/connectors`, "layout");
  return { status: "declared", id, name, installation, instance };
}
