import { GaramApiError, garamRequest } from "@/lib/garam";

/**
 * A file of an order of the signed-in person: a document they attached
 * or a result the maker handed over. The platform's answer is handed
 * through as a download, and never as a page of this origin.
 */
export async function GET(
  _request: Request,
  { params }: { params: Promise<{ order: string; file: string }> },
): Promise<Response> {
  const { order, file } = await params;
  let response: Response;
  try {
    response = await garamRequest(
      `/store/orders/${encodeURIComponent(order)}/files/${encodeURIComponent(file)}`,
    );
  } catch (error) {
    const missing = error instanceof GaramApiError && error.status === 404;
    return new Response(null, { status: missing ? 404 : 502 });
  }
  if (!response.ok || response.body === null) {
    return new Response(null, { status: response.status === 404 ? 404 : 502 });
  }
  return new Response(response.body, {
    headers: {
      "content-type": "application/octet-stream",
      "content-disposition":
        response.headers.get("content-disposition") ?? "attachment",
      "cache-control": "private, no-store",
      "x-content-type-options": "nosniff",
    },
  });
}
