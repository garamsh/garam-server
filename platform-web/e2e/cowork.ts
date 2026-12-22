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

type Page = { id: string; version: number; title: string; body?: string };

export const readPage = (seed: Seed, id: string) =>
  call<Page>(seed, "GET", `/pages/${id}`);

export const readSharing = (seed: Seed, id: string) =>
  call<{ shares: { recipient: string; role: string }[] }>(
    seed,
    "GET",
    `/nodes/${id}/sharing`,
  );

/** Makes a page at the top of the Cowork, with what it is given. */
export const makePage = (
  seed: Seed,
  draft: {
    title: string;
    body?: string;
    properties?: Record<string, unknown>;
  },
) => call<Page>(seed, "POST", "/pages", draft);

export const readComments = (seed: Seed, id: string) =>
  call<{
    comments: { id: string; thread?: string; body: string }[];
    threads?: { id: string; first: { resolved?: object } }[];
  }>(seed, "GET", `/nodes/${id}/comments`);
