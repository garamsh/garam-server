"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { Check, ChevronDown, Plus, Settings } from "lucide-react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@garam/design/ui/sidebar";
import { cn } from "@garam/design/lib/utils";

import { orgHref, parseConsolePath, type ConsoleOrg } from "./navigation";
import { useTranslator } from "@/lib/messages/locale-context";
import { roleLabel, useOrgRole } from "./org-role";
import { OrgTile } from "./org-tile";

/**
 * Moves the console between the caller's organizations, and names the
 * one on screen. Its menu marks that one, with the caller's role in it
 * once that has been read, and leads to its settings and to joining or
 * creating another. Outside an organization it reads as the
 * organizations list. `orgs` is null when the API did not answer: the
 * organization on screen is then named by its slug, and the menu still
 * leads to the list.
 */
export function OrgSwitcher({ orgs }: { orgs: readonly ConsoleOrg[] | null }) {
  const t = useTranslator();
  const { isMobile } = useSidebar();
  const location = parseConsolePath(usePathname());
  const activeSlug = location.kind === "org" ? location.org : null;
  const active = orgs?.find((org) => org.slug === activeSlug);
  const role = useOrgRole();
  const degradedSlug = orgs === null ? activeSlug : null;

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size={degradedSlug ? "lg" : "default"}
              className="group-data-[collapsible=icon]:p-1! data-[state=open]:bg-sidebar-accent data-[state=open]:text-sidebar-accent-foreground"
            >
              <span className="sr-only">Switch organization</span>
              <OrgTile name={active?.name} size="md" />
              <span className="grid min-w-0 text-left leading-tight group-data-[collapsible=icon]:hidden">
                {degradedSlug ? (
                  <>
                    <span className="truncate font-mono text-xs text-sidebar-accent-foreground">
                      {degradedSlug}
                    </span>
                    <span className="truncate text-xs text-muted-foreground">
                      Can’t load organizations
                    </span>
                  </>
                ) : (
                  <span className="truncate font-medium text-sidebar-accent-foreground">
                    {active ? active.name : "Organizations"}
                  </span>
                )}
              </span>
              <ChevronDown className="shrink-0 group-data-[collapsible=icon]:hidden" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            className="w-(--radix-dropdown-menu-trigger-width) min-w-56"
            align="start"
            side={isMobile ? "bottom" : "right"}
            sideOffset={4}
          >
            {orgs === null ? (
              <DropdownMenuItem disabled>
                Organizations couldn’t be loaded
              </DropdownMenuItem>
            ) : orgs.length === 0 ? (
              <DropdownMenuItem disabled>No organizations yet</DropdownMenuItem>
            ) : (
              orgs.map((org) => {
                const current = org.slug === activeSlug;
                return (
                  <DropdownMenuItem key={org.slug} asChild>
                    <Link
                      href={`/console/orgs/${org.slug}`}
                      aria-current={current ? "true" : undefined}
                    >
                      <OrgTile name={org.name} size="sm" />
                      <span className="truncate">{org.name}</span>
                      {current && role && (
                        <span className="ml-auto text-xs text-muted-foreground">
                          {roleLabel(t, role)}
                        </span>
                      )}
                      {current && <Check className={cn(!role && "ml-auto")} />}
                    </Link>
                  </DropdownMenuItem>
                );
              })
            )}
            <DropdownMenuSeparator />
            {active && (
              <DropdownMenuItem asChild>
                <Link href={orgHref(active.slug, "settings")}>
                  <Settings />
                  Organization settings
                </Link>
              </DropdownMenuItem>
            )}
            <DropdownMenuItem asChild>
              <Link href="/console/orgs">
                <Plus />
                Join or create an organization
              </Link>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}
