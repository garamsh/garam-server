import { Suspense } from "react";

import { chooseOrg } from "./chosen-org";
import { listConsoleOrgs } from "./console-orgs";
import { OrgShellRead } from "./org-shell-read";
import { settle } from "./read-chats";

/**
 * A screen of no organization, with the chosen one read for the menu as
 * an organization's layout reads it (ADR-0399).
 */
export function WithChosenOrg({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <>
      <Suspense fallback={null}>
        <ChosenOrgShell />
      </Suspense>
      {children}
    </>
  );
}

async function ChosenOrgShell() {
  const list = await settle(listConsoleOrgs());
  const org = list?.status === "ok" ? await chooseOrg(list.orgs) : null;
  return org && <OrgShellRead org={Promise.resolve(org)} chosen />;
}
