"use client";

import { ChevronDown, ChevronRight, Star } from "lucide-react";
import { usePathname } from "next/navigation";
import { useState } from "react";

import { Badge } from "@garam/design/ui/badge";
import {
  SidebarGroup,
  SidebarMenu,
  SidebarMenuAction,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@garam/design/ui/sidebar";

import { IntentLink } from "./intent-link";
import {
  isUnknownOrg,
  orgHref,
  parseConsolePath,
  type ConsoleOrg,
} from "./navigation";
import { useStarred } from "./starred";

function Starred({ org }: { org: string }) {
  const { known, starred, toggle } = useStarred(org);
  const pathname = usePathname();
  const { setOpen } = useSidebar();
  const [shown, setShown] = useState(true);
  const Chevron = shown ? ChevronDown : ChevronRight;
  return (
    <>
      {/* The rail has no room for the list, so its icon opens it. */}
      <SidebarGroup className="hidden group-data-[collapsible=icon]:flex">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              tooltip="Starred"
              onClick={() => {
                setShown(true);
                setOpen(true);
              }}
            >
              <Star />
              <span className="sr-only">Show starred</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarGroup>
      <SidebarGroup className="group-data-[collapsible=icon]:hidden">
        <button
          type="button"
          aria-expanded={shown}
          onClick={() => setShown(!shown)}
          className="flex h-8 items-center gap-1 rounded-md px-2 text-xs font-medium text-muted-foreground outline-none hover:text-sidebar-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring"
        >
          Starred
          <Chevron aria-hidden className="size-3.5" />
        </button>
        {shown && known && starred.length === 0 && (
          <p className="px-2 text-xs text-muted-foreground">
            Star a bot to keep it here.
          </p>
        )}
        {shown && starred.length > 0 && (
          <SidebarMenu aria-label="Starred">
            {starred.map((bot) => {
              const href = `${orgHref(org, "agents")}/${encodeURIComponent(bot.id)}`;
              const current = pathname === href;
              return (
                <SidebarMenuItem key={bot.id}>
                  <SidebarMenuButton asChild isActive={current}>
                    <IntentLink
                      href={href}
                      aria-current={current ? "page" : undefined}
                    >
                      <Badge variant="outline">Bot</Badge>
                      <span>{bot.name}</span>
                    </IntentLink>
                  </SidebarMenuButton>
                  <SidebarMenuAction
                    aria-label={`Unstar ${bot.name}`}
                    onClick={() => toggle(bot)}
                  >
                    <Star className="fill-current" />
                  </SidebarMenuAction>
                </SidebarMenuItem>
              );
            })}
          </SidebarMenu>
        )}
      </SidebarGroup>
    </>
  );
}

/**
 * The sidebar's Starred group for the organization on screen; nothing
 * outside one the caller holds.
 */
export function StarredGroup({ orgs }: { orgs: readonly ConsoleOrg[] | null }) {
  const location = parseConsolePath(usePathname());
  if (location.kind !== "org" || isUnknownOrg(location, orgs)) return null;
  return <Starred org={location.org} />;
}
