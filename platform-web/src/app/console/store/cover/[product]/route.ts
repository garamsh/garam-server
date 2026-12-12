import { GaramApiError, garamRequest } from "@/lib/garam";

/**
 * A product's cover image for the Store's cards. The image is behind
 * the session, so the browser cannot ask the platform for it directly;
 * this hands the platform's answer through with its type.
 */
export async function GET(
  _request: Request,
  { params }: { params: Promise<{ product: string }> },
): Promise<Response> {
  const { product } = await params;
  let response: Response;
  try {
    response = await garamRequest(
      `/store/products/${encodeURIComponent(product)}/image`,
    );
  } catch (error) {
    // The platform refuses a product with no cover as not found.
    const missing = error instanceof GaramApiError && error.status === 404;
    return new Response(null, { status: missing ? 404 : 502 });
  }
  if (!response.ok || response.body === null) {
    return new Response(null, { status: response.status === 404 ? 404 : 502 });
  }
  return new Response(response.body, {
    headers: {
      "content-type": response.headers.get("content-type") ?? "image/png",
      "cache-control": "private, max-age=300",
      "x-content-type-options": "nosniff",
    },
  });
}
