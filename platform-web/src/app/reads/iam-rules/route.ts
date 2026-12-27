import { isRedirectError } from "next/dist/client/components/redirect-error";

import { getIamPolicy, type IamRoleLink } from "@/features/orgs";
import { isGrnSegment } from "@/lib/grn";
import { fromElsewhere } from "@/lib/request-origin";

import { settle } from "../../console/_components/read-chats";
import { answer } from "../answer";

/** The most rules one request reads; a longer group is read in steps. */
const MOST = 20;

/**
 * What the role links named by `ids` (comma-separated) of the
 * organization `org` say, by policy id, each read from its default
 * version. A rule that is no role link, or could not be read, is left
 * out, and the screen keeps its own name. It carries no CORS header,
 * refuses a request another site started, and answers a session the
 * backend does not take 401.
 */
export async function GET(request: Request): Promise<Response> {
  if (fromElsewhere(request)) return answer(null, 403);
  const query = new URL(request.url).searchParams;
  const org = query.get("org");
  const ids = query.get("ids")?.split(",") ?? [];
  if (
    !org ||
    !isGrnSegment(org) ||
    ids.length === 0 ||
    ids.length > MOST ||
    !ids.every(isGrnSegment)
  ) {
    return answer(null, 400);
  }
  try {
    const reads = await Promise.all(
      ids.map((id) => settle(getIamPolicy(org, id))),
    );
    const links: Record<string, IamRoleLink> = {};
    for (const read of reads) {
      if (read?.status !== "ok") continue;
      const { policy, versions } = read.data;
      const body = versions.find(
        (version) => version.version === policy.defaultVersion,
      )?.body;
      if (body?.kind === "role-link") links[policy.id] = body.roleLink;
    }
    return answer({ links });
  } catch (error) {
    if (isRedirectError(error)) return answer(null, 401);
    throw error;
  }
}
