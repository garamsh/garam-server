import { isRedirectError } from "next/dist/client/components/redirect-error";

import { lookupPersonalBots } from "@/features/orgs";

import { fromElsewhere } from "@/lib/request-origin";

import { answer } from "../answer";

/**
 * The person's own bots as they stand now; null where they were not
 * read. It refuses a request another site started, and answers a
 * session the backend does not take 401.
 */
export async function GET(request: Request): Promise<Response> {
  if (fromElsewhere(request)) return answer(null, 403);
  try {
    const read = await lookupPersonalBots();
    return answer(read.status === "ok" ? read.data.bots : null);
  } catch (error) {
    if (isRedirectError(error)) return answer(null, 401);
    throw error;
  }
}
