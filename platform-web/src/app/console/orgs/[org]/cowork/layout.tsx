import { lookupCoworkPins, lookupCoworkTree } from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";

import { ReportShellCowork } from "../../../_components/cowork/report";
import { treeNode } from "../../../_components/cowork/types";

/**
 * Reports the organization's Cowork tree and pins to the list column
 * (mockup 14 screens 06 and 08), for the home and for a node's page
 * alike, with whether the caller may write. A read that was refused or
 * never answered reports none: the page says why, and the column does
 * not guess.
 */
export default async function CoworkLayout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const [tree, pins, permissions] = await Promise.all([
    lookupCoworkTree(org),
    lookupCoworkPins(org),
    checkPermissions(org, { write: { action: "iam:document.write" } }),
  ]);
  return (
    <>
      {tree.status === "ok" && (
        <ReportShellCowork
          org={org}
          nodes={tree.data.nodes.map(treeNode)}
          pins={pins.status === "ok" ? pins.data.nodes.map(treeNode) : []}
          mayWrite={permissions.get("write") !== "denied"}
        />
      )}
      {children}
    </>
  );
}
