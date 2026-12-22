import { isRedirectError } from "next/dist/client/components/redirect-error";

import { coworkRead } from "@/features/orgs";

function answer(body: unknown, status = 200): Response {
  return Response.json(body, {
    status,
    headers: {
      "cache-control": "no-store, private",
      "x-content-type-options": "nosniff",
    },
  });
}

const refused = (status: number) => answer({ ok: false, status }, status);

/**
 * One of the Cowork reads, by name, for the console's own screens. A
 * browser sends GETs side by side, where it sends Server Actions one at
 * a time. It answers what the action did, carries no CORS header and
 * refuses a request another site started. A session the backend does
 * not take is answered 401, and the caller goes to sign in.
 */
export async function GET(
  request: Request,
  { params }: { params: Promise<{ name: string }> },
): Promise<Response> {
  const from = request.headers.get("sec-fetch-site");
  if (from !== null && from !== "same-origin" && from !== "none") {
    return refused(403);
  }
  const { name } = await params;
  let given: unknown;
  try {
    given = JSON.parse(
      new URL(request.url).searchParams.get("args") ?? "[]",
    ) as unknown;
  } catch {
    return refused(400);
  }
  try {
    const found = coworkRead(name, given);
    if ("refused" in found) {
      return refused(found.refused === "name" ? 404 : 400);
    }
    return answer(await found.read);
  } catch (error) {
    if (isRedirectError(error)) return refused(401);
    throw error;
  }
}
