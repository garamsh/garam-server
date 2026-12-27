import { expect } from "@playwright/test";

import type { Seed } from "./seed";

/** Calls the api as the seeded owner, for what a spec only needs made. */
async function call<T>(
  seed: Seed,
  method: string,
  path: string,
  body?: unknown,
): Promise<T> {
  const base = process.env.GARAM_API_URL;
  if (!base) {
    throw new Error("GARAM_API_URL is unset");
  }
  const answer = await fetch(`${base}/v1/orgs/${seed.orgSlug}/cowork${path}`, {
    method,
    headers: {
      "content-type": "application/json",
      cookie: `garam_session=${seed.sessionToken}`,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  expect(answer.ok, `${method} ${path}: ${answer.status}`).toBe(true);
  return (await answer.json()) as T;
}

type Page = {
  id: string;
  version: number;
  title: string;
  body?: string;
  kind?: string;
  properties?: Record<string, unknown>;
};
type Sharing = {
  shares: { recipient: string; role: string }[];
  listedOnly: boolean;
};

export const readPage = (seed: Seed, id: string) =>
  call<Page>(seed, "GET", `/pages/${id}`);

/** Whether a member may read a page of the seeded organization now. */
export async function mayRead(
  member: { sessionToken: string },
  seed: Seed,
  id: string,
): Promise<boolean> {
  const answer = await fetch(
    `${process.env.GARAM_API_URL}/v1/orgs/${seed.orgSlug}/cowork/pages/${id}`,
    { headers: { cookie: `garam_session=${member.sessionToken}` } },
  );
  return answer.ok;
}

export const readSharing = (seed: Seed, id: string) =>
  call<Sharing>(seed, "GET", `/nodes/${id}/sharing`);

/** Shares a page with these alone. */
export const shareOnly = (
  seed: Seed,
  id: string,
  shares: {
    recipient: string;
    role: "view" | "edit" | "manage";
    pageOnly?: boolean;
  }[],
) =>
  call<unknown>(seed, "PUT", `/nodes/${id}/sharing`, {
    shares,
    listedOnly: true,
  });

/** Shares a page with these, the organization still reaching it. */
export const shareWith = (
  seed: Seed,
  id: string,
  shares: { recipient: string; role: "comment" | "edit" }[],
) =>
  call<unknown>(seed, "PUT", `/nodes/${id}/sharing`, {
    shares,
    listedOnly: false,
  });

/** What every member may do with a page not given to them by name. */
export async function setDefaultRole(seed: Seed, role: "view" | "comment") {
  const answer = await fetch(
    `${process.env.GARAM_API_URL}/v1/orgs/${seed.orgSlug}`,
    {
      method: "PATCH",
      headers: {
        "content-type": "application/json",
        cookie: `garam_session=${seed.sessionToken}`,
      },
      body: JSON.stringify({ coworkDefaultRole: role }),
    },
  );
  expect(answer.ok, `default role: ${answer.status}`).toBe(true);
}

/** Writes a page's body over the version it is at. */
export async function writeBody(seed: Seed, id: string, body: string) {
  const { version } = await readPage(seed, id);
  await call<Page>(seed, "PATCH", `/pages/${id}`, { version, body });
}

export const listVersions = (seed: Seed, id: string) =>
  call<{ versions: { version: number; tag?: string; name?: string }[] }>(
    seed,
    "GET",
    `/pages/${id}/versions`,
  );

/** Makes a page, at the top of the Cowork unless given a parent. */
export const makePage = (
  seed: Seed,
  draft: {
    title: string;
    body?: string;
    parent?: string;
    properties?: Record<string, unknown>;
  },
) => call<Page>(seed, "POST", "/pages", draft);

export const readComments = (seed: Seed, id: string) =>
  call<{
    comments: { id: string; thread?: string; body: string }[];
    threads?: { id: string; first: { resolved?: object } }[];
  }>(seed, "GET", `/nodes/${id}/comments`);

/** Moves a page to the trash. */
export const trash = (seed: Seed, id: string) =>
  call<Page>(seed, "DELETE", `/pages/${id}`);

/** A task of the seeded organization, waiting for `assignee`. */
export const makeTask = (seed: Seed, title: string, assignee: string) =>
  call<unknown>(seed, "POST", "/tasks", {
    title,
    forOwner: false,
    assignee,
  });
