import { GaramApiError, garamRequest } from "@/lib/garam";
import { EXPORT_POLICY } from "@/lib/security-headers";

/** The files a Cowork page is exported to here; a PDF is the HTML printed. */
export const EXPORT_FORMATS = ["markdown", "html"] as const;
export type ExportFormat = (typeof EXPORT_FORMATS)[number];

/**
 * Hands the platform's export of a page through as a download, never
 * as a page of this origin (ADR-0299). A format other than the two
 * answers 400 without asking the platform.
 */
export async function passExport(
  path: string,
  request: Request,
): Promise<Response> {
  const format = new URL(request.url).searchParams.get("format");
  if (!EXPORT_FORMATS.includes(format as ExportFormat)) {
    return new Response(null, { status: 400 });
  }
  let response: Response;
  try {
    response = await garamRequest(`${path}?format=${format}`);
  } catch (error) {
    const missing = error instanceof GaramApiError && error.status === 404;
    return new Response(null, { status: missing ? 404 : 502 });
  }
  if (!response.ok || response.body === null) {
    return new Response(null, { status: response.status === 404 ? 404 : 502 });
  }
  return new Response(response.body, {
    headers: {
      "content-type":
        format === "html"
          ? "text/html; charset=utf-8"
          : "text/markdown; charset=utf-8",
      "content-disposition":
        response.headers.get("content-disposition") ?? "attachment",
      // The proxy sets the same on this address; its header is the one
      // that reaches the browser.
      "content-security-policy": EXPORT_POLICY,
      "cache-control": "private, no-store",
      "x-content-type-options": "nosniff",
    },
  });
}
