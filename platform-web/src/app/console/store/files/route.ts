import { forwardUpload } from "@/lib/upload";

/**
 * A document for the order about to be placed, which the order form
 * sends one file at a time and then names by identifier when it places
 * the order. The file never passes through a Server Action, whose body
 * is limited to 1 MB.
 */
export async function POST(request: Request): Promise<Response> {
  return forwardUpload(
    request,
    (name) => `/store/files?name=${encodeURIComponent(name)}`,
  );
}
