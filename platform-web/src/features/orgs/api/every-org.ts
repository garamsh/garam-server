// How a list of every organization says how it read each one
// (ADR-0395). garam's contract has these fields; the SDK that carries
// them also requires fields of a team that garam does not send yet, so
// they are declared here.
import { z } from "zod";

/** How reading one of the caller's organizations went. */
export type OrgRead = {
  org: string;
  name: string;
  state: "read" | "slow" | "unavailable";
};

export type ListHow = {
  /** One entry for each organization, absent where all are read as one. */
  orgs?: OrgRead[];
  /** How reading what is of no organization of the caller's went. */
  outsideOrgs?: OrgRead["state"];
};

const State = z.enum(["read", "slow", "unavailable"]);

export const ListHowShape = {
  orgs: z
    .array(z.object({ org: z.string(), name: z.string(), state: State }))
    .optional(),
  outsideOrgs: State.optional(),
};

/** An organization's identifier, to name one to read alone. */
export const OrgId = z.string().min(1).max(512);

/** A list's address: the page `pageToken` names, of `org` alone if given. */
export function everyOrgPath(path: string, pageToken?: string, org?: string) {
  const query = new URLSearchParams({
    ...(org ? { org } : {}),
    ...(pageToken ? { pageToken } : {}),
  }).toString();
  return query ? `${path}?${query}` : path;
}
