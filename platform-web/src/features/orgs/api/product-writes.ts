"use server";

import { revalidatePath } from "next/cache";
import { z } from "zod";

import { garamFetchAuthenticated, refusal } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import type { components } from "@garam/platform-sdk-ts/api";

import type { RegistrationState } from "./registration-writes";

type Schemas = components["schemas"];

/** The words of the request's language, for a refusal this module words itself. */
async function words() {
  return translator(await readLocale());
}

const MAX_COVER_BYTES = 512 << 10;

/** Reads a cover the form carried as a file into the data: URL the server takes. */
async function coverOf(
  file: FormDataEntryValue | null,
): Promise<string | null> {
  if (!(file instanceof File) || file.size === 0) return "";
  if (file.size > MAX_COVER_BYTES) return null;
  const bytes = Buffer.from(await file.arrayBuffer()).toString("base64");
  return `data:${file.type};base64,${bytes}`;
}

type Write = {
  org: string;
  path: string;
  method: "POST" | "PUT" | "PATCH" | "DELETE";
  body?: unknown;
  /** What the page revalidates once the write is made. */
  revalidate: string;
};

async function send(write: Write): Promise<RegistrationState> {
  try {
    await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(write.org)}${write.path}`,
      z.unknown(),
      {
        method: write.method,
        headers:
          write.body === undefined
            ? undefined
            : { "content-type": "application/json" },
        body: write.body === undefined ? undefined : JSON.stringify(write.body),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath(`/console/orgs/${write.org}/${write.revalidate}`, "layout");
  return { status: "done" };
}

async function refused(
  key: "products.refused" | "products.coverRefused" | "products.limits.refused",
): Promise<RegistrationState> {
  return { status: "error", message: (await words())(key) };
}

const Draft = z.object({
  org: z.string().min(1),
  name: z.string().trim().min(1).max(200),
  manager: z.string().min(1),
});

/** Makes a product, which starts unpublished with no process. */
export async function createProduct(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Draft.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, name, manager } = parsed.data;
  return send({
    org,
    path: "/products",
    method: "POST",
    body: { name, manager } satisfies Schemas["ProductDraft"],
    revalidate: "products",
  });
}

const LimitField = z
  .string()
  .trim()
  .transform((v) => (v === "" ? undefined : Number(v)))
  .pipe(z.number().int().min(1).max(1000000).optional());

/**
 * Sets the limits the organization puts on the orders its products
 * receive. A field left empty is no limit: the platform sets none.
 */
export async function setProductLimits(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      ordersPerMonth: LimitField,
      ordersPerPersonPerDay: LimitField,
      botHoursPerMonth: LimitField,
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.limits.refused");
  const { org, ordersPerMonth, ordersPerPersonPerDay, botHoursPerMonth } =
    parsed.data;
  return send({
    org,
    path: "/product-limits",
    method: "PUT",
    body: {
      ordersPerMonth,
      ordersPerPersonPerDay,
      botHoursPerMonth,
    } satisfies Schemas["ProductLimitsInput"],
    revalidate: "products",
  });
}

/** Writes what the Store shows of a product, with its cover where one is chosen. */
export async function promoteProduct(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      product: z.string().min(1),
      title: z.string().trim().max(200),
      summary: z.string().trim().max(300),
      introduction: z.string().trim().max(131072),
      kind: z.enum(["code", "docs", "design", "ops", "other"]),
      durationHours: z.coerce.number().int().min(0).max(8760),
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const cover = await coverOf(formData.get("cover"));
  if (cover === null) return refused("products.coverRefused");
  const { org, product, title, summary, introduction, kind, durationHours } =
    parsed.data;
  return send({
    org,
    path: `/products/${encodeURIComponent(product)}/promotion`,
    method: "PUT",
    body: {
      title,
      summary,
      introduction,
      kind,
      durationHours,
      ...(cover === "" ? {} : { image: cover }),
    } satisfies Schemas["ProductPromotion"],
    revalidate: "products",
  });
}

/** Shows a product in the Store, or hides it. */
export async function publishProduct(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      product: z.string().min(1),
      published: z.enum(["true", "false"]),
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, product, published } = parsed.data;
  return send({
    org,
    path: `/products/${encodeURIComponent(product)}/publication`,
    method: "PUT",
    body: {
      published: published === "true",
    } satisfies Schemas["ProductPublication"],
    revalidate: "products",
  });
}

/** Adds a process after the ones named, owned by a member. */
export async function addProductProcess(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      product: z.string().min(1),
      name: z.string().trim().min(1).max(200),
      owner: z.string().min(1),
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, product, name, owner } = parsed.data;
  const next = formData.getAll("next").map(String);
  return send({
    org,
    path: `/products/${encodeURIComponent(product)}/processes`,
    method: "POST",
    body: { name, owner, next } satisfies Schemas["ProductProcessDraft"],
    revalidate: "products",
  });
}

/** Adds an item to a process of the board. */
export async function addProductItem(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      process: z.string().min(1),
      title: z.string().trim().min(1).max(200),
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, process, title } = parsed.data;
  return send({
    org,
    path: "/product-items",
    method: "POST",
    body: { process, title } satisfies Schemas["ProductItemDraft"],
    revalidate: "products",
  });
}

/** Hands an item on to the processes named, or finishes it where none is. */
export async function moveProductItem(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({ org: z.string().min(1), item: z.string().min(1) })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, item } = parsed.data;
  const next = formData.getAll("next").map(String);
  const path = `/product-items/${encodeURIComponent(item)}`;
  return next.length === 0
    ? send({
        org,
        path: `${path}/finish`,
        method: "POST",
        revalidate: "products",
      })
    : send({
        org,
        path: `${path}/hand-on`,
        method: "POST",
        body: { next } satisfies Schemas["ProductHandOn"],
        revalidate: "products",
      });
}

/** Writes to the orderer of a received order, as the maker (`iam:product.work`). */
export async function sayToOrderer(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      order: z.string().min(1),
      body: z.string().trim().min(1).max(10000),
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, order, body } = parsed.data;
  return send({
    org,
    path: `/product-orders/${encodeURIComponent(order)}/messages`,
    method: "POST",
    body: { body } satisfies Schemas["OrderMessageDraft"],
    revalidate: "products",
  });
}

/** Removes a result file of a received order, as the maker (`iam:product.work`). */
export async function removeOrderResult(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({
      org: z.string().min(1),
      order: z.string().min(1),
      file: z.string().min(1),
    })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused("products.refused");
  const { org, order, file } = parsed.data;
  return send({
    org,
    path: `/product-orders/${encodeURIComponent(order)}/files/${encodeURIComponent(file)}`,
    method: "DELETE",
    revalidate: "products",
  });
}
