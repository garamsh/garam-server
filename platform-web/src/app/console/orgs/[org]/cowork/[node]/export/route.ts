import { passExport } from "@/lib/cowork-export";

/** A page of the organization's Cowork as a Markdown or HTML file. */
export async function GET(
  request: Request,
  { params }: { params: Promise<{ org: string; node: string }> },
): Promise<Response> {
  const { org, node } = await params;
  return passExport(
    `/orgs/${encodeURIComponent(org)}/cowork/nodes/${encodeURIComponent(node)}/export`,
    request,
  );
}
