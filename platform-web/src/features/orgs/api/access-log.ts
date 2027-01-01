import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components, operations } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/** One line of the access log (ADR-0473 decision 12). */
export type AccessLogLine = components["schemas"]["AccessLogLine"];
/** A page of the log, newest first. */
export type AccessLogPage = components["schemas"]["AccessLogPage"];
/** What a line is about, as the log is filtered by. */
export type AccessLogKind = components["schemas"]["AccessLogKind"];
/** What the log is asked by (ADR-0473 decision 13). */
export type AccessLogQuery = NonNullable<
  operations["listAccessLog"]["parameters"]["query"]
>;

const Name = z.object({ grn: z.string(), name: z.string().optional() });

const Values = z.object({
  role: z.string().optional(),
  roles: z.array(z.string()).optional(),
  state: z.string().optional(),
  on: z.boolean().optional(),
  version: z.number().int().optional(),
  name: z.string().optional(),
  place: Name.optional(),
  value: z.string().optional(),
  responsible: Name.optional(),
  readers: z.array(Name).optional(),
});

// A kind or a value garam may add later is read as it stands, so that
// one line of it does not lose the page (ADR-0473 decision 12).
const added = <T extends string>() => z.custom<T>((v) => typeof v === "string");

const Line = parserFor<AccessLogLine>()(
  z.object({
    id: z.string(),
    at: z.string(),
    who: z.object({
      kind: added<AccessLogLine["who"]["kind"]>(),
      grn: z.string().optional(),
      name: z.string().optional(),
    }),
    owner: Name.optional(),
    askedBy: z.array(Name).optional(),
    kind: added<AccessLogKind>(),
    event: z.string(),
    item: Name.optional(),
    member: Name.optional(),
    result: z.enum(["allowed", "denied"]),
    changed: z.array(z.string()).optional(),
    before: Values.optional(),
    after: Values.optional(),
    count: z.number().int().optional(),
    lastAt: z.string().optional(),
    openedAt: z.string().optional(),
    turn: z
      .object({
        start: added<NonNullable<AccessLogLine["turn"]>["start"]>(),
        outsideContent: z.boolean(),
      })
      .optional(),
    signIn: z
      .object({
        kind: added<NonNullable<AccessLogLine["signIn"]>["kind"]>(),
        method:
          added<
            NonNullable<NonNullable<AccessLogLine["signIn"]>["method"]>
          >().optional(),
        at: z.string(),
      })
      .optional(),
    device: z.string().optional(),
    undoable: z.boolean(),
    undoneBy: z
      .object({
        id: z.string(),
        at: z.string(),
        who: z.object({
          kind: added<AccessLogLine["who"]["kind"]>(),
          grn: z.string().optional(),
          name: z.string().optional(),
        }),
      })
      .optional(),
    undoes: z
      .object({
        id: z.string(),
        at: z.string(),
        event: z.string(),
        before: Values.optional(),
        after: Values.optional(),
      })
      .optional(),
    call: z
      .object({
        tool: z.string(),
        reads: z.boolean().optional(),
        allowedBy: Name.optional(),
        state: z.string().optional(),
      })
      .optional(),
  }),
);

const Page = parserFor<AccessLogPage>()(
  z.object({
    lines: z.array(Line),
    nextPageToken: z.string().min(1).optional(),
    automaticCount: z.number().int().optional(),
    deniedSince: z.string(),
    openedWithheld: z.boolean(),
    deniedIncomplete: z.boolean().optional(),
    openedIncomplete: z.boolean().optional(),
    qHasMore: z.boolean().optional(),
  }),
);

/**
 * A page of an organization's access log. Reading it asks
 * `iam:audit.read`, so a refusal is a state of its own; a page reading
 * this also reads the organization, whose refusal stays not-found
 * (ADR-0011).
 */
export function listAccessLog(
  org: string,
  query: AccessLogQuery = {},
): Promise<RefusableRead<AccessLogPage>> {
  const asked = new URLSearchParams();
  for (const [name, value] of Object.entries(query)) {
    if (value === undefined) continue;
    for (const one of [value].flat()) asked.append(name, String(one));
  }
  const search = asked.size > 0 ? `?${asked}` : "";
  return refusableRead(
    garamFetchAuthenticated(`/orgs/${orgPath(org)}/access-log${search}`, Page),
  );
}
