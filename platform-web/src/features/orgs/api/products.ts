import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** An organization's product, its process and an item on its board (ADR-0266). */
export type Product = components["schemas"]["Product"];
export type ProductProcess = components["schemas"]["ProductProcess"];
export type ProductItem = components["schemas"]["ProductItem"];
export type ProductBoard = components["schemas"]["ProductBoard"];

/** An order a product of the organization received (ADR-0267). */
export type ProductOrder = components["schemas"]["Order"];

type ProductList = components["schemas"]["ProductList"];

const ProductParser = parserFor<Product>()(
  z.object({
    id: z.string(),
    org: z.string(),
    name: z.string(),
    manager: z.string(),
    promotion: z.object({
      title: z.string(),
      summary: z.string(),
      introduction: z.string(),
      hasImage: z.boolean(),
      kind: z.enum(["code", "docs", "design", "ops", "other"]),
      durationHours: z.number(),
    }),
    published: z.boolean(),
    processes: z.number(),
    openItems: z.number(),
    createdAt: z.string(),
  }),
);

const ProcessParser = parserFor<ProductProcess>()(
  z.object({
    id: z.string(),
    product: z.string(),
    name: z.string(),
    owner: z.string(),
    next: z.array(z.string()),
  }),
);

const ItemParser = parserFor<ProductItem>()(
  z.object({
    id: z.string(),
    product: z.string(),
    process: z.string(),
    parent: z.string().optional(),
    title: z.string(),
    content: z.string(),
    state: z.enum(["open", "waiting", "done"]),
    subItems: z.array(z.string()),
    changedAt: z.string(),
  }),
);

const ProductListParser = parserFor<ProductList>()(
  z.object({ products: z.array(ProductParser) }),
);

const ProductBoardParser = parserFor<ProductBoard>()(
  z.object({
    product: ProductParser,
    processes: z.array(ProcessParser),
    items: z.array(ItemParser),
  }),
);

/**
 * The organization's products (`iam:product.read`): a refusal is said as
 * one, and an unanswered read is not an empty list.
 */
export function lookupProducts(org: string): Promise<RefusableRead<Product[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/products`,
      ProductListParser,
    ).then((list) => list.products),
  );
}

/** One product with its processes and the items in them. */
export function lookupProductBoard(
  org: string,
  product: string,
): Promise<RefusableRead<ProductBoard>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/products/${encodeURIComponent(product)}/board`,
      ProductBoardParser,
    ),
  );
}

export const OrderParser = parserFor<ProductOrder>()(
  z.object({
    id: z.string(),
    product: z.string().optional(),
    productName: z.string(),
    maker: z.string(),
    makerDeleted: z.boolean().optional(),
    placedBy: z.string(),
    for: z.enum(["me", "organization", "bot"]),
    forSubject: z.string(),
    title: z.string(),
    request: z.string(),
    state: z.enum(["open", "delivered", "withdrawn"]),
    turn: z.enum(["orderer", "maker", "none"]),
    result: z.string(),
    placedAt: z.string(),
    deliveredAt: z.string().optional(),
  }),
);

const OrderListParser = parserFor<components["schemas"]["OrderList"]>()(
  z.object({ orders: z.array(OrderParser) }),
);

/** One received order with the places its item has been and the conversation. */
export type ProductOrderDetail = components["schemas"]["OrderDetail"];

/** A file an order carries: a document attached or a result handed over (ADR-0275). */
export type OrderFile = components["schemas"]["OrderFile"];

export const OrderFileParser = parserFor<OrderFile>()(
  z.object({
    id: z.string(),
    role: z.enum(["attachment", "result"]),
    name: z.string(),
    mediaType: z.string(),
    size: z.number(),
    createdAt: z.string(),
  }),
);

export const OrderDetailParser = parserFor<ProductOrderDetail>()(
  z.object({
    order: OrderParser,
    files: z.array(OrderFileParser),
    steps: z.array(z.object({ process: z.string(), at: z.string() })),
    messages: z.array(
      z.object({
        id: z.string(),
        author: z.string(),
        side: z.enum(["orderer", "maker"]),
        kind: z.enum(["message", "change"]),
        body: z.string(),
        at: z.string(),
      }),
    ),
  }),
);

/** One order a product received, with its steps and conversation (`iam:product.read`). */
export function lookupProductOrder(
  org: string,
  order: string,
): Promise<RefusableRead<ProductOrderDetail>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/product-orders/${encodeURIComponent(order)}`,
      OrderDetailParser,
    ),
  );
}

/** The orders a product received, newest first (`iam:product.read`). */
export function lookupProductOrders(
  org: string,
  product: string,
): Promise<RefusableRead<ProductOrder[]>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/products/${encodeURIComponent(product)}/orders`,
      OrderListParser,
    ).then((list) => list.orders),
  );
}

export type ProductLimits = components["schemas"]["ProductLimits"];

const ProductLimitsParser = parserFor<ProductLimits>()(
  z.object({
    ordersPerMonth: z.number().optional(),
    ordersPerPersonPerDay: z.number().optional(),
    botHoursPerMonth: z.number().optional(),
    received: z.number(),
    botMinutes: z.number(),
    since: z.string(),
    until: z.string(),
  }),
);

/**
 * The limits the organization set on the orders its products receive,
 * and what they received this calendar month (`iam:product.read`).
 */
export function lookupProductLimits(
  org: string,
): Promise<RefusableRead<ProductLimits>> {
  return refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/product-limits`,
      ProductLimitsParser,
    ),
  );
}
