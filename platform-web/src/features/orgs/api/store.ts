import { z } from "zod";

import { getSession } from "@/features/auth";
import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import { checkPermissions } from "@/lib/permission-check";
import type { components } from "@garam/platform-sdk-ts/api";

import { OrderDetailParser, OrderParser } from "./products";
import type { ProductOrder, ProductOrderDetail } from "./products";
import { listOrgs, refusableRead, type OrgRead } from "./orgs";
import { lookupRegisteredBots } from "./registered-bots";
import type { StoreKind } from "../store-kinds";

/** A published product as the Store shows it (ADR-0267). */
export type StoreProduct = components["schemas"]["StoreProduct"];

const StoreProductParser = parserFor<StoreProduct>()(
  z.object({
    id: z.string(),
    org: z.string(),
    orgName: z.string(),
    name: z.string(),
    title: z.string(),
    summary: z.string(),
    introduction: z.string(),
    hasImage: z.boolean(),
    kind: z.enum(["code", "docs", "design", "ops", "other"]),
    durationHours: z.number(),
    chain: z
      .array(
        z.object({
          id: z.string(),
          name: z.string(),
          next: z.array(z.string()),
        }),
      )
      .optional(),
    maker: z
      .object({ products: z.number(), people: z.number(), bots: z.number() })
      .optional(),
    createdAt: z.string(),
  }),
);

/** The kinds in the order the filter shows them. */
export const storeKinds: readonly StoreKind[] = [
  "code",
  "docs",
  "design",
  "ops",
  "other",
];

const StoreListParser = parserFor<components["schemas"]["StoreProductList"]>()(
  z.object({ products: z.array(StoreProductParser) }),
);

const OrderListParser = parserFor<components["schemas"]["OrderList"]>()(
  z.object({ orders: z.array(OrderParser) }),
);

async function settled<T>(read: Promise<T>): Promise<OrgRead<T>> {
  const answer = await refusableRead(read);
  return answer.status === "ok" ? answer : { status: "unreachable" };
}

/** The published products, newest first, narrowed by a search over title, intro and organization. */
export function lookupStoreProducts(
  query: string,
  kind?: StoreKind,
): Promise<OrgRead<StoreProduct[]>> {
  const params = new URLSearchParams();
  if (query.trim() !== "") params.set("q", query);
  if (kind !== undefined) params.set("kind", kind);
  const search = params.size === 0 ? "" : `?${params.toString()}`;
  return settled(
    garamFetchAuthenticated(`/store/products${search}`, StoreListParser).then(
      (list) => list.products,
    ),
  );
}

/** One published product with its introduction; the Store holding none such is not found. */
export function lookupStoreProduct(id: string): Promise<OrgRead<StoreProduct>> {
  return settled(
    garamFetchAuthenticated(
      `/store/products/${encodeURIComponent(id)}`,
      StoreProductParser,
    ),
  );
}

/** The orders the signed-in person placed, in any name, newest first. */
export function lookupMyOrders(): Promise<OrgRead<ProductOrder[]>> {
  return settled(
    garamFetchAuthenticated("/store/orders", OrderListParser).then(
      (list) => list.orders,
    ),
  );
}

/** One order of the signed-in person with its steps and conversation. */
export function lookupMyOrder(
  id: string,
): Promise<OrgRead<ProductOrderDetail>> {
  return settled(
    garamFetchAuthenticated(
      `/store/orders/${encodeURIComponent(id)}`,
      OrderDetailParser,
    ),
  );
}

/** A name an order may be placed in, beside the person's own. */
export type OrderingName = {
  kind: "organization" | "bot";
  /** The organization's identifier or the bot's GRN, as the order takes it. */
  subject: string;
  name: string;
};

/**
 * The names the person may order in besides their own: each
 * organization where the server lets them order for it, and each of
 * their active registered bots. An organization that denies the check
 * or the bot list is left out, since the person may not act for it; a
 * read that fails any other way sets `failed`, so the form says so
 * instead of offering fewer names in silence. The order itself is
 * checked again where it is placed.
 */
export async function lookupOrderingNames(): Promise<{
  names: OrderingName[];
  failed: boolean;
}> {
  let failed = false;
  const [orgs, session] = await Promise.all([
    listOrgs().catch(() => {
      failed = true;
      return [];
    }),
    getSession(),
  ]);
  const me = session.status === "signed-in" ? session.user.grn : null;
  const names = await Promise.all(
    orgs.map(async (org): Promise<OrderingName[]> => {
      const slug = org.grn.slice(org.grn.lastIndexOf("/") + 1);
      const [may, bots] = await Promise.all([
        checkPermissions(slug, {
          order: { action: "iam:product.order" },
        }).catch(() => null),
        lookupRegisteredBots(slug).catch(() => null),
      ]);
      // An answer that is neither a decision nor a refusal is a read
      // that failed.
      if (may === null || may.get("order") === "unknown") failed = true;
      if (bots === null || bots.status === "unreachable") failed = true;
      const found: OrderingName[] = [];
      if (may?.get("order") === "allowed") {
        found.push({ kind: "organization", subject: slug, name: org.name });
      }
      if (bots?.status === "ok" && me !== null) {
        for (const bot of bots.data) {
          if (bot.state === "active" && bot.owner.grn === me) {
            found.push({
              kind: "bot",
              subject: bot.grn,
              name: `${bot.name} · ${org.name}`,
            });
          }
        }
      }
      return found;
    }),
  );
  return { names: names.flat(), failed };
}
