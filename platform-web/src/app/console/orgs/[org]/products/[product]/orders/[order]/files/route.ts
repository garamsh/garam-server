import { revalidatePath } from "next/cache";

import { forwardUpload } from "@/lib/upload";

/**
 * A result file the maker hands over with a received order, sent as the
 * file's own bytes rather than through a Server Action, whose body is
 * limited to 1 MB.
 */
export async function POST(
  request: Request,
  { params }: { params: Promise<{ org: string; order: string }> },
): Promise<Response> {
  const { org, order } = await params;
  const answer = await forwardUpload(
    request,
    (name) =>
      `/orgs/${encodeURIComponent(org)}/product-orders/${encodeURIComponent(order)}/files?name=${encodeURIComponent(name)}`,
  );
  if (answer.ok) revalidatePath(`/console/orgs/${org}/products`, "layout");
  return answer;
}
