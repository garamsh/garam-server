// The relay's routes a browser is approved by, through the chat's own
// origin. Their shapes are garam's api/openapi.yaml.

import type { Signed } from "@garam/remote-ts/document";
import type { Envelope } from "@garam/remote-ts/envelope";

/** What a device needs before it signs anything. */
export type RemoteState = {
  account: string;
  session: string;
  /** garam's time as it answered. */
  now: string;
  /** The device this session claimed, which is the only one it can be. */
  device?: string;
  /** How far this browser's clock was ahead of it then. */
  behind: number;
  list?: { id: string; hash: string; sequence: number };
};

/** An open approval and the parts given so far that a browser reads. */
export type OpenApproval = {
  approval: string;
  way: "qr" | "numbers";
  /**
   * What the listed device says it is adding. It only picks whether this
   * page takes part by itself: the proof and the signatures decide.
   */
  adds?: "phone" | "pc" | "browser";
  /** When garam ends it, by garam's clock. */
  endsAt: string;
  commitment?: string;
  listedOffer?: Signed;
  newOffer?: Signed;
  /** By code, the proof of the device that scanned it. */
  proof?: string;
};

/** How long garam is given to answer one call. */
const ANSWER = 30 * 1000;

/** An answer that is not the one the call is for. */
export class Answered extends Error {
  constructor(
    readonly status: number,
    call: string,
  ) {
    super(`${call}: ${status}`);
  }
}

/** Whether a failed call may go through when asked again. */
export function passes(error: unknown): boolean {
  if (error instanceof Answered) {
    return error.status >= 500 || error.status === 429;
  }
  // fetch's own failures: no network, and no answer in time.
  return (
    error instanceof TypeError ||
    (error instanceof DOMException && error.name === "TimeoutError")
  );
}

async function call(
  method: string,
  path: string,
  body?: unknown,
): Promise<Response> {
  return fetch(path, {
    method,
    cache: "no-store",
    signal: AbortSignal.timeout(ANSWER),
    ...(body !== undefined && {
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  });
}

async function done(
  method: string,
  path: string,
  body?: unknown,
): Promise<Response> {
  const response = await call(method, path, body);
  if (!response.ok) {
    throw new Answered(response.status, `${method} ${path}`);
  }
  return response;
}

// A 404 of these two says there is nothing, not that something failed.
async function found<T>(path: string): Promise<T | null> {
  const response = await call("GET", path);
  if (response.status === 404) return null;
  if (!response.ok) throw new Answered(response.status, `GET ${path}`);
  return (await response.json()) as T;
}

/** Null where the server has no remote devices. */
export async function remoteState(): Promise<RemoteState | null> {
  const state = await found<RemoteState>("/v1/me/remote");
  return state && { ...state, behind: Date.now() - Date.parse(state.now) };
}

/** Null where no approval is open. */
export const openApproval = () =>
  found<OpenApproval>("/v1/me/remote/approvals");

export async function givePart(
  approval: string,
  part: "commitment" | "new-offer",
  given: { value: string } | { document: Signed },
): Promise<void> {
  await done("PUT", `/v1/me/remote/approvals/${approval}/parts/${part}`, given);
}

export async function endApproval(approval: string): Promise<void> {
  await done("DELETE", `/v1/me/remote/approvals/${approval}`);
}

// Every member of a paged answer, page by page.
async function all<T>(path: string, member: string): Promise<T[]> {
  const items: T[] = [];
  let token: string | undefined;
  const given = new Set<string>();
  do {
    const query = token ? `?pageToken=${encodeURIComponent(token)}` : "";
    const response = await done("GET", `${path}${query}`);
    const page = (await response.json()) as Record<string, unknown>;
    items.push(...(page[member] as T[]));
    token = page.nextPageToken as string | undefined;
    // A token that comes again would be followed for good.
    if (token && given.has(token)) {
      throw new Error(`GET ${path}: the same page again`);
    }
    if (token) given.add(token);
  } while (token);
  return items;
}

/** Every entry of a list, the first one first. */
export const listEntries = (list: string) =>
  all<Signed>(`/v1/me/remote/lists/${list}/entries`, "entries");

/** The leavings of the listed browsers that are signed out. */
export async function leavings(): Promise<Signed[]> {
  const devices = await deviceStates();
  return devices.flatMap(({ leaving }) => (leaving ? [leaving] : []));
}

/** What garam knows of a listed device beside the signed list. */
export type DeviceState = {
  device: string;
  connected: boolean;
  lastConnectedAt?: string;
  keyDocument: Signed;
  /** A browser's, once it signed out. */
  leaving?: Signed;
};

export const deviceStates = () =>
  all<DeviceState>("/v1/me/remote/devices", "devices");

/** Hands garam one envelope for the device its head names. */
export async function sendEnvelope(envelope: Envelope): Promise<void> {
  await done("POST", "/v1/me/remote/envelopes", { envelope });
}

/** Names one envelope that was taken, which garam then deletes. */
export type EnvelopeName = {
  from: string;
  class: string;
  number: number;
  ciphertextHash: string;
};

/** Says which envelopes the device took, at most 200. */
export async function took(
  id: string,
  envelopes: EnvelopeName[],
): Promise<void> {
  await done("POST", `/v1/me/remote/devices/${id}/taken`, { envelopes });
}

/** Hands garam a leaving by its signature alone, with no session. */
export async function leave(leaving: Signed): Promise<void> {
  await done("POST", "/v1/remote/leavings", leaving);
}

/** Says at garam which device this session is. */
export async function claimDevice(id: string, claim: Signed): Promise<void> {
  await done("PUT", `/v1/me/remote/devices/${id}/session`, claim);
}

/** Gives garam what it hands out once this session is signed out. */
export async function giveLeaving(id: string, leaving: Signed): Promise<void> {
  await done("PUT", `/v1/me/remote/devices/${id}/leaving`, leaving);
}
