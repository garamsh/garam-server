"use client";

import { MessagesSquare } from "lucide-react";
import { usePathname } from "next/navigation";

import {
  SidebarGroup,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@garam/design/ui/sidebar";

import { IntentLink } from "./intent-link";
import {
  CONSOLE_NAV,
  SETTINGS_ENTRY,
  isUnknownOrg,
  navEntryCurrent,
  navSection,
  orgHref,
  parseConsolePath,
  type ConsoleLocation,
  type ConsoleOrg,
  type NavEntry,
} from "./navigation";
import { useOrgShell } from "./org-shell";

/**
 * An entry's link, to the first of its sections the caller may read;
 * nothing where the server denies every one.
 */
function NavItem({
  entry,
  org,
  location,
  hidden,
}: {
  entry: NavEntry;
  org: string;
  location: ConsoleLocation;
  hidden: ReadonlySet<string>;
}) {
  const target = entry.sections.find((segment) => !hidden.has(segment));
  if (target === undefined) return null;
  const current = navEntryCurrent(entry, target, location);
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        asChild
        isActive={current !== undefined}
        tooltip={entry.label}
      >
        <IntentLink href={orgHref(org, target)} aria-current={current}>
          <entry.icon />
          <span>{entry.label}</span>
        </IntentLink>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

/** "A", "A and B", "A, B and C". */
function listed(labels: readonly string[]): string {
  return labels.length < 2
    ? labels.join("")
    : `${labels.slice(0, -1).join(", ")} and ${labels.at(-1)}`;
}

/** Says once which sections were left out. The collapsed rail has no room. */
function HiddenNote({ labels }: { labels: readonly string[] }) {
  return (
    <p className="px-4 pt-4 text-xs text-muted-foreground group-data-[collapsible=icon]:hidden">
      {listed(labels)} hidden: no policy lets you read{" "}
      {labels.length === 1 ? "it" : "them"}.
    </p>
  );
}

/**
 * The organization's workspace in cowork, where its people and agents
 * write, message and keep their tasks: another app, so a plain link
 * rather than a section (ADR-0127 §10).
 */
function CoworkLink({ url, org }: { url: string; org: string }) {
  return (
    <SidebarGroup className="pt-3 pb-0 group-data-[collapsible=icon]:pt-2">
      <SidebarMenu>
        <SidebarMenuItem>
          <SidebarMenuButton asChild tooltip="Cowork">
            <a href={`${url.replace(/\/$/, "")}/${encodeURIComponent(org)}`}>
              <MessagesSquare />
              <span>Cowork</span>
            </a>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarGroup>
  );
}

/**
 * The sidebar's entries for the selected organization, as
 * `CONSOLE_NAV` declares them (ADR-0204), and the link to its cowork
 * workspace where `cowork` names where cowork is served. A section
 * whose read the server denies the caller is left out, here and in
 * Organization settings, and the sidebar says so once; until the
 * answer arrives, or where it never does, every section stays. Nothing
 * is offered for an organization the caller's list does not hold,
 * since every link would lead to the same not-found page; `orgs` is
 * null when the list was not answered, and the entries stay.
 */
export function ConsoleNav({
  orgs,
  cowork,
}: {
  orgs: readonly ConsoleOrg[] | null;
  cowork?: string;
}) {
  const location = parseConsolePath(usePathname());
  const hidden = new Set(useOrgShell()?.hidden);
  if (location.kind !== "org" || isUnknownOrg(location, orgs)) return null;

  const left = [...CONSOLE_NAV, SETTINGS_ENTRY]
    .flatMap((entry) => entry.sections)
    .filter((segment) => hidden.has(segment))
    .flatMap((segment) => navSection(segment)?.label ?? []);

  return (
    <nav aria-label="Organization sections">
      <SidebarGroup className="pb-0">
        <SidebarMenu>
          {CONSOLE_NAV.map((entry) => (
            <NavItem
              key={entry.label}
              entry={entry}
              org={location.org}
              location={location}
              hidden={hidden}
            />
          ))}
        </SidebarMenu>
      </SidebarGroup>
      {cowork && <CoworkLink url={cowork} org={location.org} />}
      {left.length > 0 && <HiddenNote labels={left} />}
    </nav>
  );
}

/** The sidebar footer's link to Organization settings. */
export function SettingsNavLink({
  orgs,
}: {
  orgs: readonly ConsoleOrg[] | null;
}) {
  const location = parseConsolePath(usePathname());
  const hidden = new Set(useOrgShell()?.hidden);
  if (location.kind !== "org" || isUnknownOrg(location, orgs)) return null;
  return (
    <SidebarMenu aria-label="Organization">
      <NavItem
        entry={SETTINGS_ENTRY}
        org={location.org}
        location={location}
        hidden={hidden}
      />
    </SidebarMenu>
  );
}
