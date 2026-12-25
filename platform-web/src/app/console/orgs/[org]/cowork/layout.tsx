import {
  lookupCoworkPageTree,
  lookupCoworkPeople,
  lookupCoworkPinnedPages,
  lookupCoworkRootPages,
  lookupCoworkTeams,
} from "@/features/orgs";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";

import { AskedDrawer } from "../../../_components/cowork/asked-drawer";
import { DrawerActions } from "../../../_components/cowork/drawer-actions";
import { KindActions } from "../../../_components/cowork/kind-actions";
import { ReportShellCowork } from "../../../_components/cowork/report";
import { Toasts } from "../../../_components/cowork/toasts";

/** The page a new one at the top goes after. */
function lastOf(
  roots: readonly { id: string; position: string; reserved?: "memory" }[],
) {
  return roots
    .filter((page) => !page.reserved)
    .sort((a, b) => (a.position < b.position ? -1 : 1))
    .at(-1)?.id;
}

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
      lookupCoworkPageTree(org, { withoutTasks: true }),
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
  const user = people.find((person) => person.you)?.id ?? "";
  const mayWrite = permissions.get("write") !== "denied";
  const after = roots.status === "ok" ? lastOf(roots.data.pages) : undefined;
  return (
    <>
      {tree.status === "ok" && (
        <ReportShellCowork
          org={org}
          tree={tree.data.pages}
          drawers={tree.data.drawers === true}
          pins={pins.status === "ok" ? pins.data.pages : []}
          memory={memory}
          people={people}
          teams={teams}
          timeZone={timeZone}
          mayWrite={mayWrite}
        />
      )}
      {children}
      <AskedDrawer org={org} read={tree.status === "ok"} />
      {roots.status === "ok" && mayWrite && (
        <KindActions org={org} user={user} after={after} />
      )}
      {tree.status === "ok" && tree.data.drawers === true && (
        <DrawerActions
          org={org}
          user={user}
          tree={tree.data.pages}
          mayWrite={mayWrite}
          after={after}
        />
      )}
      <Toasts />
    </>
  );
}
