import {
  lookupCoworkPageTree,
  lookupCoworkPeople,
  lookupCoworkPinnedPages,
  lookupCoworkRootPages,
  lookupCoworkTeams,
} from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";

import { ReportShellCowork } from "../../../_components/cowork/report";
import { CoworkPorts } from "../../../_components/cowork/ports";
import { Toasts } from "../../../_components/cowork/toasts";

/**
 * Reports the organization's Cowork tree and pins to the list column,
 * for the home and for a page alike, with whether the caller may write.
 * A read that was refused or never answered reports none: the page says
 * why, and the column does not guess.
 */
export default async function CoworkLayout({
  children,
  params,
}: {
  children: React.ReactNode;
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const [tree, pins, roots, people, teams, permissions, timeZone] =
    await Promise.all([
      lookupCoworkPageTree(org),
      lookupCoworkPinnedPages(org),
      lookupCoworkRootPages(org),
      lookupCoworkPeople(org),
      lookupCoworkTeams(org),
      checkPermissions(org, { write: { action: "iam:document.write" } }),
      readTimeZone(),
    ]);
  const memory =
    roots.status === "ok"
      ? roots.data.pages.find((page) => page.reserved === "memory")?.id
      : undefined;
  return (
    <>
      {tree.status === "ok" && (
        <ReportShellCowork
          org={org}
          tree={tree.data.pages}
          pins={pins.status === "ok" ? pins.data.pages : []}
          memory={memory}
          people={people}
          teams={teams}
          timeZone={timeZone}
          mayWrite={permissions.get("write") !== "denied"}
        />
      )}
      <CoworkPorts>{children}</CoworkPorts>
      <Toasts />
    </>
  );
}
