import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One node of an organization's Cowork (ADR-0287). */
export type CoworkNode = components["schemas"]["CoworkNode"];
export type CoworkNodeType = components["schemas"]["CoworkNodeType"];
export type CoworkDrawer = components["schemas"]["CoworkDrawer"];
export type CoworkNodeList = components["schemas"]["CoworkNodeList"];

export const COWORK_TYPES = [
  "drawer",
  "page",
  "chat_room",
  "schedule",
  "todo",
  "file",
  "canvas",
] as const satisfies readonly CoworkNodeType[];

const Type = z.enum(COWORK_TYPES);
const Field = z.object({
  name: z.string(),
  kind: z.enum(["text", "number", "date", "person", "select", "checkbox"]),
  options: z.array(z.string()).optional(),
});
const Drawer = z.object({
  fields: z.array(Field).optional(),
  defaultType: Type.optional(),
  template: z.string().optional(),
  view: z.enum(["list", "table", "board", "calendar"]).optional(),
});

const Node = z.object({
  id: z.string(),
  path: z.string(),
  parent: z.string(),
  name: z.string(),
  type: Type,
  reserved: z.enum(["trash", "memory"]).optional(),
  body: z.string().optional(),
  properties: z.record(z.string(), z.unknown()),
  drawer: Drawer.optional(),
  trashedFrom: z.string().optional(),
  file: z.object({ mediaType: z.string(), bytes: z.number() }).optional(),
  author: z.string(),
  editor: z.string(),
  version: z.number(),
  size: z.number(),
  createdAt: z.string(),
  changedAt: z.string(),
});

const NodeParser = parserFor<CoworkNode>()(Node);
const ListParser = parserFor<CoworkNodeList>()(
  z.object({ nodes: z.array(Node), next: z.string().optional() }),
);

const base = (org: string) => `/orgs/${orgPath(org)}/cowork`;

/**
 * Every node of the organization's Cowork outside the trash and the
 * bots' memory, by path, without bodies (ADR-0288).
 */
export function lookupCoworkTree(
  org: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/tree`, ListParser),
  );
}

/** The organization's pinned nodes, first pinned first. */
export function lookupCoworkPins(
  org: string,
): Promise<RefusableRead<CoworkNodeList>> {
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/pins`, ListParser),
  );
}

/**
 * What a drawer holds, by name, 200 to a page; `""` is the top and
 * `after` the name the page before ended at.
 */
export function lookupCoworkChildren(
  org: string,
  parent: string,
  after?: string,
): Promise<RefusableRead<CoworkNodeList>> {
  const search = new URLSearchParams({
    ...(parent ? { parent } : {}),
    ...(after ? { after } : {}),
  }).toString();
  const query = search ? `?${search}` : "";
  return refusableRead(
    garamFetchAuthenticated(`${base(org)}/nodes${query}`, ListParser),
  );
}

/** One node with its body. */
export function lookupCoworkNode(
  org: string,
  id: string,
): Promise<RefusableRead<CoworkNode>> {
  return refusableRead(
    garamFetchAuthenticated(
      `${base(org)}/nodes/${encodeURIComponent(id)}`,
      NodeParser,
    ),
  );
}
