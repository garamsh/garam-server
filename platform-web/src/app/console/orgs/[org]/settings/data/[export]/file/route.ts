import {
  companyDataHref,
  REFUSED_QUERY,
  resumeHref,
} from "@/lib/company-data-address";
import { GaramApiError, garamRequest } from "@/lib/garam";
import { fromElsewhere } from "@/lib/request-origin";
import { signInAgainPath } from "@/lib/sign-in-path";

const seeOther = (location: string) =>
  new Response(null, { status: 303, headers: { location } });

/**
 * The file of a download of the organization's data (garam ADR-0484),
 * handed through as it comes and never as a page of this origin. Each
 * request is a download that every owner and administrator is told of,
 * so one a link on another origin makes is refused. A sign-in too old goes
 * to sign in and back to the page, which asks again; any other refusal
 * is said on the page.
 */
export async function GET(
  request: Request,
  { params }: { params: Promise<{ org: string; export: string }> },
): Promise<Response> {
  if (fromElsewhere(request)) {
    return new Response(null, { status: 403 });
  }
  const { org, export: id } = await params;
  let response: Response;
  try {
    response = await garamRequest(
      `/orgs/${encodeURIComponent(org)}/exports/${encodeURIComponent(id)}/file`,
      { signal: request.signal },
    );
  } catch (error) {
    const signIn =
      error instanceof GaramApiError &&
      (error.status === 401 || error.reason?.code === "sign_in_again");
    return seeOther(
      signIn
        ? signInAgainPath(resumeHref(org, { act: "download", id }))
        : `${companyDataHref(org)}?${REFUSED_QUERY}=1`,
    );
  }
  const headers = new Headers({
    "content-type": "application/zip",
    "content-disposition":
      response.headers.get("content-disposition") ?? "attachment",
    "cache-control": "private, no-store",
    "x-content-type-options": "nosniff",
  });
  // The browser tells by it a file that was cut from a whole one.
  const length = response.headers.get("content-length");
  if (length !== null) headers.set("content-length", length);
  return new Response(response.body, { headers });
}

/** Next.js would answer a HEAD by a GET, which is a download. */
export function HEAD(): Response {
  return new Response(null, { status: 405, headers: { allow: "GET" } });
}
