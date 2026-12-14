import { passExport } from "@/lib/cowork-export";

/** A page shared with the signed-in person as a Markdown or HTML file. */
export async function GET(
  request: Request,
  { params }: { params: Promise<{ share: string }> },
): Promise<Response> {
  const { share } = await params;
  return passExport(
    `/me/cowork/shared/${encodeURIComponent(share)}/export`,
    request,
  );
}
