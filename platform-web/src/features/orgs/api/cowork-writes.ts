"use server";

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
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
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/cowork`, "layout");
  return { status: "done" };
}

const node = (id: string) => `/nodes/${encodeURIComponent(id)}`;

const Types = z.enum([
  "drawer",
  "page",
  "chat_room",
  "schedule",
  "todo",
  "file",
  "canvas",
]);

const Draft = z.object({
  org: z.string().min(1),
  parent: z.string().default(""),
  name: z.string().trim().min(1).max(100),
  type: Types,
});

/** The part of a made node the write goes on with. */
const Created = z.object({ id: z.string().min(1) });

/**
 * Makes a node in a drawer, of the type picked (ADR-0287), and opens
 * it on its own page as the desktop does (ADR-0358): a page with its
 * body being written (ADR-0354), since writing it is what comes next.
 */
export async function createCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, parent, ...draft } = parsed.data;
  let created: z.infer<typeof Created>;
  try {
    created = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/cowork/nodes`,
      Created,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          ...draft,
          ...(parent ? { parent } : {}),
        } satisfies Schemas["CoworkNodeDraft"]),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${org}/cowork`, "layout");
  // What was made opens, as the desktop opens it (ADR-0358); a page
  // opens with its body being written.
  redirect(
    `/console/orgs/${org}/cowork/${encodeURIComponent(created.id)}${draft.type === "page" ? "?edit" : ""}`,
  );
}

const Rename = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  parent: z.string().default(""),
  name: z.string().trim().min(1).max(100),
});

/** Renames a node where it is: a rename is a move to the same drawer. */
export async function renameCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Rename.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id, parent, name } = parsed.data;
  return send(org, "POST", `${node(id)}/move`, {
    parent,
    name,
  } satisfies Schemas["CoworkNodeMove"]);
}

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

const ScheduleForm = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  version: z.coerce.number().int().min(1),
  start: z.iso.datetime({ offset: true }),
  end: z.union([z.iso.datetime({ offset: true }), z.literal("")]).default(""),
  room: z.string().default(""),
});

/**
 * Changes a schedule's time, attendees and room whole (ADR-0294). The
 * form sends each attendee as an `attendee` of its own, and the times
 * as instants the page read in the person's own zone.
 */
export async function changeCoworkSchedule(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = ScheduleForm.safeParse(Object.fromEntries(formData));
  const attendees = formData.getAll("attendee").map(String).filter(Boolean);
  if (!parsed.success) return refused();
  const { org, id, version, start, end, room } = parsed.data;
  return send(org, "PATCH", node(id), {
    version,
    schedule: {
      start,
      ...(end ? { end } : {}),
      attendees: [...new Set(attendees)],
      ...(room ? { room } : {}),
    },
  } satisfies Schemas["CoworkNodeChange"]);
}

const TodoForm = z.object({
  org: z.string().min(1),
  id: z.string().min(1),
  version: z.coerce.number().int().min(1),
  assignee: z.string().default(""),
  accountable: z.string().default(""),
  status: z.enum(["planned", "doing", "waiting", "done"]),
  due: z
    .union([z.string().regex(/^\d{4}-\d{2}-\d{2}$/), z.literal("")])
    .default(""),
});

/**
 * Changes a to-do's assignee, status and due date whole, keeping the
 * bots' runs (ADR-0294). Accountable stays the person who answered for
 * it unless the form names another.
 */
export async function changeCoworkTodo(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = TodoForm.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { org, id, version, assignee, accountable, status, due } = parsed.data;
  return send(org, "PATCH", node(id), {
    version,
    todo: {
      status,
      ...(assignee ? { assignee } : {}),
      ...(accountable ? { accountable } : {}),
      ...(due ? { due } : {}),
    },
  } satisfies Schemas["CoworkNodeChange"]);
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

/** Moves a node, with what it holds, to the trash. */
export async function trashCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) => send(org, "DELETE", node(id)));
}

/** Puts a node in the trash back where it was. */
export async function restoreCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) => send(org, "POST", `${node(id)}/restore`));
}

/** Deletes a node in the trash for good. */
export async function purgeCoworkNode(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  return one(formData, (org, id) => send(org, "POST", `${node(id)}/purge`));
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
