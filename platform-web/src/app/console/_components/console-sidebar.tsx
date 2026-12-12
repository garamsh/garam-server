import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
} from "@garam/design/ui/sidebar";
import { Skeleton } from "@garam/design/ui/skeleton";
import { getSession } from "@/features/auth";
import { redirectToSignIn } from "@/lib/sign-in-redirect";

import { ConsoleNav, SettingsNavLink } from "./console-nav";
import { listConsoleOrgs } from "./console-orgs";
import { OrgSwitcher } from "./org-switcher";
import { SidebarResizeHandle } from "./sidebar-resize-handle";
import { SidebarToggle } from "./sidebar-toggle";
import { StarredGroup } from "./starred-group";
import { readLocale } from "@/lib/locale-server";

import { UserMenu } from "./user-menu";

/**
 * Centres the 32px controls in the 64px rail the collapsed sidebar
 * leaves: the primitive's 8px inset is sized for its own 48px rail.
 */
const RAIL_INSET =
  "group-data-[collapsible=icon]:**:data-[slot=sidebar-group]:px-4 group-data-[collapsible=icon]:**:data-[slot=sidebar-header]:px-4 group-data-[collapsible=icon]:**:data-[slot=sidebar-footer]:px-4";

/**
 * The sidebar and everything it needs a request for. The session check
 * stays load-bearing here: `proxy.ts` only checks that a cookie exists,
 * so an expired or revoked session lands on the login page rather than
 * on an empty console.
 *
 * A read the API never answered degrades the control it fed rather
 * than dropping it, so switching organization, the theme and signing
 * out stay reachable through an outage. The layout mounts this behind a
 * `<Suspense>` with no boundary, so throwing here takes the whole shell
 * down, and a shell that renders is what leaves the page free to report
 * the outage.
 */
export async function ConsoleSidebar() {
  const [orgs, session, locale] = await Promise.all([
    listConsoleOrgs(),
    getSession(),
    readLocale(),
  ]);
  if (session.status === "signed-out") {
    await redirectToSignIn();
  }

  const list = orgs.status === "ok" ? orgs.orgs : null;
  return (
    <Sidebar collapsible="icon" className={RAIL_INSET}>
      <SidebarHeader>
        <div className="hidden flex-col items-center gap-2 group-data-[collapsible=icon]:flex">
          <BrandMark
            linkComponent={Link}
            wordmark="garam"
            className="gap-0 text-2xl [&>span]:sr-only"
          />
          <SidebarToggle action="show" />
        </div>
        <div className="flex items-center gap-1">
          <div className="min-w-0 flex-1">
            <OrgSwitcher orgs={list} />
          </div>
          <SidebarToggle action="hide" />
        </div>
      </SidebarHeader>
      <SidebarContent>
        <ConsoleNav orgs={list} />
        <StarredGroup orgs={list} />
      </SidebarContent>
      <SidebarFooter>
        <SettingsNavLink orgs={list} />
        <UserMenu
          locale={locale}
          nickname={
            session.status === "signed-in" ? session.user.nickname : null
          }
        />
      </SidebarFooter>
      <SidebarResizeHandle />
    </Sidebar>
  );
}

/** The sidebar's frame while its two reads are in flight. */
export function ConsoleSidebarFallback() {
  return (
    <Sidebar collapsible="icon" className={RAIL_INSET}>
      <SidebarHeader>
        <Skeleton className="h-8 w-full" />
      </SidebarHeader>
      <SidebarContent />
      <SidebarFooter>
        <Skeleton className="h-12 w-full" />
      </SidebarFooter>
    </Sidebar>
  );
}
