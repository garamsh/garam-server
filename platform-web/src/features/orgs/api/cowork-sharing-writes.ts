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

const nodePath = (org: string, id: string) =>
  `/orgs/${encodeURIComponent(org)}/cowork/nodes/${encodeURIComponent(id)}`;
const coworkPage = (org: string) => `/console/orgs/${org}/cowork`;
const sharedPath = (share: string) =>
  `/me/cowork/shared/${encodeURIComponent(share)}`;

const Shares = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  shares: z.string(),
});
const ShareList = z
  .array(
    z.object({
      recipient: z.string().min(1).max(512),
      role: z.enum(["view", "comment", "edit", "manage"]),
    }),
  )
  .max(50);

/**
 * Sets who a page is shared with: the list in `shares`, as JSON, takes
 * the place of who it was shared with (ADR-0299).
 */
export async function setCoworkShares(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Shares.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  let shares: z.infer<typeof ShareList>;
  try {
    shares = ShareList.parse(JSON.parse(parsed.data.shares));
  } catch {
    return refused();
  }
  const { org, id } = parsed.data;
  return send(`${nodePath(org, id)}/sharing`, "PUT", coworkPage(org), {
    shares: shares.map((share) => ({ ...share, pageOnly: false })),
  } satisfies Schemas["CoworkShareList"]);
}

const Target = z.object({ org: z.string().min(1), id: z.string().min(1) });

/** Publishes a page at a public link, or keeps the link it has. */
export async function publishCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Target.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id } = parsed.data;
  return send(`${nodePath(org, id)}/publication`, "PUT", coworkPage(org));
}

/** Takes a page off its public link, which stops answering. */
export async function unpublishCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Target.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id } = parsed.data;
  return send(`${nodePath(org, id)}/publication`, "DELETE", coworkPage(org));
}

const NodeComment = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  body: z.string().trim().min(1).max(8192),
});

/** Comments on an organization's page as the member. */
export async function commentCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = NodeComment.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id, body } = parsed.data;
  return send(`${nodePath(org, id)}/comments`, "POST", coworkPage(org), {
    body,
  } satisfies Schemas["CoworkCommentDraft"]);
}

const SharedComment = z.object({
  share: z.string().min(1),
  body: z.string().trim().min(1).max(8192),
});

/** Comments on a page shared with the signed-in person. */
export async function commentSharedPage(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = SharedComment.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { share, body } = parsed.data;
  return send(`${sharedPath(share)}/comments`, "POST", "/console/shared", {
    body,
  } satisfies Schemas["CoworkCommentDraft"]);
}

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
