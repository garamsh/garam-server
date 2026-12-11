"use client";

import { SlidersHorizontal } from "lucide-react";
import { usePathname } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import {
  SidebarGroup,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from "@garam/design/ui/sidebar";
import { useStoredItem } from "@/hooks/use-stored-item";

import { IntentLink } from "./intent-link";
import { MenuEditor } from "./menu-editor";
import { MENU_PREFS_KEY, parseMenuPrefs } from "./menu-prefs";
import {
  CONSOLE_MENU,
  SETTINGS_ENTRY,
  isUnknownOrg,
  navEntryCurrent,
  navSection,
  orgHref,
  parseConsolePath,
  type ConsoleLocation,
  type ConsoleOrg,
  type MenuEntry,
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
 * A screen of the organization's workspace in cowork, where its people
 * and agents write and message: another app, so a plain link rather
 * than a section (ADR-0127 §10).
 */
function CoworkItem({
  entry,
  href,
}: {
  entry: Extract<MenuEntry, { coworkPath: string }>;
  href: string;
}) {
  return (
    <SidebarMenuItem>
      <SidebarMenuButton asChild tooltip={entry.label}>
        <a href={href}>
          <entry.icon />
          <span>{entry.label}</span>
        </a>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

function Menu({
  org,
  location,
  hidden,
  cowork,
}: {
  org: string;
  location: ConsoleLocation;
  hidden: ReadonlySet<string>;
  cowork?: string;
}) {
  const [raw, store] = useStoredItem(MENU_PREFS_KEY);
  const [editing, setEditing] = useState(false);
  // Closing the editor removes the focused button, so the focus goes
  // back to what opened it.
  const editButton = useRef<HTMLButtonElement>(null);
  const closed = useRef(false);
  useEffect(() => {
    if (editing || !closed.current) return;
    closed.current = false;
    editButton.current?.focus();
  }, [editing]);
  const { state, isMobile } = useSidebar();
  const prefs = parseMenuPrefs(
    raw,
    CONSOLE_MENU.map((entry) => entry.id),
  );
  const offered = prefs.order
    .flatMap((id) => CONSOLE_MENU.find((entry) => entry.id === id) ?? [])
    .filter((entry) =>
      "coworkPath" in entry
        ? Boolean(cowork)
        : entry.sections.some((segment) => !hidden.has(segment)),
    );
  const left = offered.filter((entry) => prefs.hidden.includes(entry.id));

  // The rail has no room to edit in.
  if (editing && (isMobile || state === "expanded")) {
    return (
      <MenuEditor
        entries={offered}
        prefs={prefs}
        onChange={(next) => store(JSON.stringify(next))}
        onReset={() => store(null)}
        onDone={() => {
          closed.current = true;
          setEditing(false);
        }}
      />
    );
  }

  return (
    <SidebarGroup className="pb-0">
      <SidebarMenu>
        {offered
          .filter((entry) => !prefs.hidden.includes(entry.id))
          .map((entry) =>
            "coworkPath" in entry ? (
              <CoworkItem
                key={entry.id}
                entry={entry}
                href={`${cowork?.replace(/\/$/, "")}/${encodeURIComponent(org)}${entry.coworkPath}`}
              />
            ) : (
              <NavItem
                key={entry.id}
                entry={entry}
                org={org}
                location={location}
                hidden={hidden}
              />
            ),
          )}
        <SidebarMenuItem className="group-data-[collapsible=icon]:hidden">
          <SidebarMenuButton
            ref={editButton}
            size="sm"
            className="text-muted-foreground"
            onClick={() => setEditing(true)}
          >
            <SlidersHorizontal />
            <span>
              Edit menu
              {left.length > 0 && ` · ${left.length} hidden`}
            </span>
          </SidebarMenuButton>
        </SidebarMenuItem>
      </SidebarMenu>
    </SidebarGroup>
  );
}

/**
 * The sidebar's menu for the selected organization, as `CONSOLE_MENU`
 * declares it (ADR-0224), in the order and with the entries this
 * browser keeps. Chat and Documents are offered where `cowork` names
 * where cowork is served. A section whose read the server denies the
 * caller is left out, here and in Settings, and the sidebar says so
 * once; until the answer arrives, or where it never does, every section
 * stays. Nothing is offered for an organization the caller's list does
 * not hold, since every link would lead to the same not-found page;
 * `orgs` is null when the list was not answered, and the entries stay.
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

  const left = ["agents", ...SETTINGS_ENTRY.sections]
    .filter((segment) => hidden.has(segment))
    .flatMap((segment) => navSection(segment)?.label ?? []);

  return (
    <nav aria-label="Organization sections">
      <Menu
        org={location.org}
        location={location}
        hidden={hidden}
        cowork={cowork}
      />
      {left.length > 0 && <HiddenNote labels={left} />}
    </nav>
  );
}

/**
 * The sidebar footer's way to Settings: the organization's where one is
 * on screen and the caller may read any of it, and the visitor's own
 * otherwise.
 */
export function SettingsNavLink({
  orgs,
}: {
  orgs: readonly ConsoleOrg[] | null;
}) {
  const location = parseConsolePath(usePathname());
  const hidden = new Set(useOrgShell()?.hidden);
  if (
    location.kind === "org" &&
    !isUnknownOrg(location, orgs) &&
    SETTINGS_ENTRY.sections.some((segment) => !hidden.has(segment))
  ) {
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
  const current = location.kind === "sessions";
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <SidebarMenuButton
          asChild
          isActive={current}
          tooltip={SETTINGS_ENTRY.label}
        >
          <IntentLink
            href="/console/sessions"
            aria-current={current ? "page" : undefined}
          >
            <SETTINGS_ENTRY.icon />
            <span>{SETTINGS_ENTRY.label}</span>
          </IntentLink>
        </SidebarMenuButton>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}
