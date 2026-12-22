// How a task call answers a browser, shared by the reads and the
// writes. A thrown error's words and code do not reach it, so an
// expected refusal is returned with both.
import { z } from "zod";

import { GaramApiError, refusal } from "@/lib/garam";

export type TaskReply<T> =
  | { ok: true; value: T }
  | { ok: false; status: number; code?: string; message: string };

const Id = z.string().min(1).max(512);

export const coworkPath = (org: string) =>
  `/orgs/${encodeURIComponent(Id.parse(org))}/cowork`;
export const pagePath = (org: string, id: string) =>
  `${coworkPath(org)}/pages/${encodeURIComponent(Id.parse(id))}`;

export function send(method: string, body?: unknown): RequestInit {
  return body === undefined
    ? { method }
    : {
        method,
        headers: { "content-type": "application/json" },
        body: JSON.stringify(body),
      };
}

export async function reply<T>(run: () => Promise<T>): Promise<TaskReply<T>> {
  try {
    return { ok: true, value: await run() };
  } catch (error) {
    const { message } = refusal(error);
    const api = error instanceof GaramApiError ? error : null;
    return {
      ok: false,
      status: api?.status ?? 0,
      ...(api?.reason && { code: api.reason.code }),
      message,
    };
  }
}
