import { isRedirectError } from "next/dist/client/components/redirect-error";

import { lookupStatuses } from "@/features/orgs";

import { settle } from "../../console/_components/read-chats";
import { answer, fromElsewhere } from "../answer";

/** How long one organization's read is waited for. */
const DEADLINE_MS = 5_000;

/**
 * Who is online or at work in the organization `org` names, by GRN;
 * null where it was not read in time or the caller may not ask. A
 * browser sends GETs side by side, so a slow organization holds back
 * neither the others nor the screen's Server Actions, which it sends
 * one at a time. It carries no CORS header, refuses a request another
 * site started, and answers a session the backend does not take 401.
 */
export async function GET(request: Request): Promise<Response> {
  if (fromElsewhere(request)) return answer(null, 403);
  const org = new URL(request.url).searchParams.get("org");
  if (!org) return answer(null, 400);
  try {
    const read = await settle(
      lookupStatuses(org, AbortSignal.timeout(DEADLINE_MS)),
    );
    return answer(read?.status === "ok" ? Object.fromEntries(read.data) : null);
  } catch (error) {
    if (isRedirectError(error)) return answer(null, 401);
    throw error;
  }
}
