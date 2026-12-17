import type { components } from "@garam/platform-sdk-ts/api";

/** What the Store files a product under; the shop window's filter and a product's form offer these. */
export type StoreKind = components["schemas"]["ProductKind"];

/** The kinds in the order the filter shows them. */
export const storeKinds: readonly StoreKind[] = [
  "code",
  "docs",
  "design",
  "ops",
  "other",
];
