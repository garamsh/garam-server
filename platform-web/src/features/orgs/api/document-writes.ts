"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import type { RegistrationState } from "./registration-writes";

type Schemas = components["schemas"];

/** What the form of a write carried, said where it is not one the API takes. */
async function refused(): Promise<RegistrationState> {
  return {
    status: "error",
    message: translator(await readLocale())("documents.refused"),
  };
}

async function send(
  org: string,
  method: "POST" | "PATCH",
  path: string,
  body: unknown,
): Promise<RegistrationState> {
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}${path}`,
      z.unknown(),
      {
        method,
        headers: { "content-type": "application/json" },
        body: JSON.stringify(body),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/documents`, "layout");
  return { status: "done" };
}

const Folder = z.object({
  org: z.string().min(1),
  name: z.string().trim().min(1).max(200),
});

/** Makes a folder for the organization's documents. */
export async function createDocumentFolder(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Folder.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  return send(parsed.data.org, "POST", "/document-folders", {
    name: parsed.data.name,
  } satisfies Schemas["DocumentFolderDraft"]);
}

const Format = z.enum(["md", "html", "txt"]);

const Draft = z.object({
  org: z.string().min(1),
  title: z.string().trim().min(1).max(200),
  description: z.string().max(1000).default(""),
  format: Format,
  folder: z.string().default(""),
  content: z.string().max(131072).default(""),
});

/**
 * Writes a new document. The console writes the text formats; a canvas
 * is drawn where the drawing editor is, and read here.
 */
export async function createDocument(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, folder, ...draft } = parsed.data;
  return send(org, "POST", "/documents", {
    ...draft,
    ...(folder ? { folder } : {}),
  } satisfies Schemas["DocumentDraft"]);
}

const Change = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  version: z.coerce.number().int().min(1),
  title: z.string().trim().min(1).max(200),
  description: z.string().max(1000),
  content: z.string().max(131072),
});

/**
 * Saves what was written over the version the form was drawn from, which
 * the platform merges into what others wrote since; where it cannot, the
 * refusal says to read the latest and write again.
 */
export async function changeDocument(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Change.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id, ...change } = parsed.data;
  return send(
    org,
    "PATCH",
    `/documents/${encodeURIComponent(id)}`,
    change satisfies Schemas["DocumentChange"],
  );
}

const Share = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  access: z.enum(["edit", "view"]),
});

/** Says what the organization's members may do to a document. */
export async function shareDocument(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Share.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id, access } = parsed.data;
  return send(org, "PATCH", `/documents/${encodeURIComponent(id)}`, {
    access,
  } satisfies Schemas["DocumentChange"]);
}

const Move = z.object({
  org: z.string().min(1),
  folder: z.string().optional(),
});

/**
 * Files every document the caller made in a folder, or at the top where
 * none is named.
 */
export async function moveOwnDocuments(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Move.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  return send(parsed.data.org, "POST", "/documents/mine", {
    ...(parsed.data.folder ? { folder: parsed.data.folder } : {}),
  } satisfies Schemas["DocumentMove"]);
}
