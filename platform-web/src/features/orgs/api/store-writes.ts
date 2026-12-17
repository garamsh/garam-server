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
    message: translator(await readLocale())("store.refused"),
  };
}

const Placing = z.object({
  product: z.string().min(1),
  title: z.string().trim().min(1).max(200),
  request: z.string().trim().max(131072),
  // "me", or "organization:<identifier>" / "bot:<grn>".
  as: z.string().min(1),
});

/** Places an order for the product in the name chosen, and opens it. */
export async function placeOrder(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Placing.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  const { product, title, request, as } = parsed.data;
  const split = as.indexOf(":");
  const kind = split < 0 ? as : as.slice(0, split);
  const subject = split < 0 ? undefined : as.slice(split + 1);
  if (kind !== "me" && kind !== "organization" && kind !== "bot") {
    return refused();
  }
  // The documents were sent apart, each as its own bytes to the Store's
  // upload route (a Server Action reads at most 1 MB), and arrive here
  // as the identifiers it answered.
  const files = formData
    .getAll("file")
    .filter(
      (entry): entry is string => typeof entry === "string" && entry !== "",
    );
  if (files.length > 10) return refused();
  let id: string;
  try {
    const order = await garamFetchAuthenticated(
      `/store/products/${encodeURIComponent(product)}/orders`,
      z.object({ id: z.string() }),
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          title,
          request,
          for: kind,
          ...(subject === undefined ? {} : { subject }),
          ...(files.length === 0 ? {} : { files }),
        } satisfies Schemas["OrderDraft"]),
      },
    );
    id = order.id;
  } catch (error) {
    return refusal(error, "placeOrder");
  }
  revalidatePath("/console/store", "layout");
  redirect(`/console/store/orders/${encodeURIComponent(id)}`);
}

async function send(
  order: string,
  path: string,
  body?: unknown,
): Promise<RegistrationState> {
  try {
    await garamFetchAuthenticated(
      `/store/orders/${encodeURIComponent(order)}${path}`,
      z.unknown(),
      {
        method: "POST",
        headers:
          body === undefined
            ? undefined
            : { "content-type": "application/json" },
        body: body === undefined ? undefined : JSON.stringify(body),
      },
    );
  } catch (error) {
    return refusal(error);
  }
  revalidatePath("/console/store", "layout");
  return { status: "done" };
}

const Saying = z.object({
  order: z.string().min(1),
  body: z.string().trim().min(1).max(10000),
});

/** Writes to the maker in an order's conversation. */
export async function sayInOrder(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Saying.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  return send(parsed.data.order, "/messages", {
    body: parsed.data.body,
  } satisfies Schemas["OrderMessageDraft"]);
}

/** Asks for changes to a delivered order, which opens the work again. */
export async function askChanges(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = Saying.safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  return send(parsed.data.order, "/changes", {
    body: parsed.data.body,
  } satisfies Schemas["OrderMessageDraft"]);
}

/** Withdraws an order while it is open. */
export async function withdrawOrder(
  _state: RegistrationState,
  formData: FormData,
): Promise<RegistrationState> {
  const parsed = z
    .object({ order: z.string().min(1) })
    .safeParse(Object.fromEntries(formData));
  if (!parsed.success) return refused();
  return send(parsed.data.order, "/withdrawal");
}
