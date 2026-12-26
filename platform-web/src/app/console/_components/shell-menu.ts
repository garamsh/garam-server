import {
  Bot,
  FileText,
  Inbox,
  NotebookText,
  MessageCircle,
  Settings,
  Users,
  type LucideIcon,
} from "lucide-react";

import type { MessageKey } from "@/lib/messages";

import { MY_BOTS, MY_DOCUMENTS, orgHref } from "./navigation";
import type { OrgRole } from "./org-role";

/** One list of a menu entry: where it leads and what it is called. */
export type ShellItem = {
  label: MessageKey;
  /** The section below the organization; "" is its landing page. */
  segment: string;
  /** The lists one level down under this item, shown beneath it. */
  children?: readonly ShellItem[];
  /** A heading set above this item, opening a group of the list. */
  group?: MessageKey;
  /**
   * The item whose row stands for this page: it has no row of its own,
   * and its parent's row is marked while it is on screen.
   */
  under?: string;
  /** Shown to administrators only. */
  adminOnly?: boolean;
  /** Shown to everyone else only: an administrator finds it in Admin. */
  memberOnly?: boolean;
};

/** An entry of the menu (ADR-0399). */
export type ShellEntry = {
  id: "chat" | "inbox" | "bots" | "documents" | "teams" | "cowork" | "admin";
  label: MessageKey;
  icon: LucideIcon;
  /** The page of an entry that lists no organization's section. */
  href?: string;
  /** What its list column holds once it is opened. */
  items: readonly ShellItem[];
  /** The action at the end of the list column's top row. */
  action?: { label: MessageKey; segment: string };
};

/**
 * The person's own, the same whichever organization is chosen
 * (ADR-0399): the upper group. Chat and Inbox list every
 * organization's; their address names the one whose page is drawn.
 */
export const MY_MENU: readonly ShellEntry[] = [
  {
    id: "chat",
    label: "shell.menu.chat",
    icon: MessageCircle,
    items: [{ label: "shell.chat.chat", segment: "chat" }],
    action: { label: "chat.new", segment: "chat?new=1" },
  },
  {
    id: "inbox",
    label: "shell.menu.inbox",
    icon: Inbox,
    items: [{ label: "shell.menu.inbox", segment: "mail" }],
  },
  {
    id: "bots",
    label: "shell.menu.mybots",
    icon: Bot,
    href: MY_BOTS,
    items: [],
  },
  {
    id: "documents",
    label: "shell.menu.documents",
    icon: FileText,
    href: MY_DOCUMENTS,
    items: [],
  },
];

/** The chosen organization's: the lower group. */
export const ORG_MENU: readonly ShellEntry[] = [
  {
    id: "teams",
    label: "shell.menu.teams",
    icon: Users,
    items: [
      { label: "shell.menu.teams", segment: "teams" },
      // The Teams screen lists the bots, so a member has no row for
      // them; their pages mark Teams.
      {
        label: "shell.bots.bots",
        segment: "agents",
        under: "teams",
        memberOnly: true,
      },
      { label: "shell.menu.people", segment: "people" },
    ],
  },
  {
    id: "cowork",
    label: "shell.menu.cowork",
    icon: NotebookText,
    items: [{ label: "shell.cowork.cowork", segment: "cowork" }],
  },
  {
    id: "admin",
    label: "shell.menu.admin",
    icon: Settings,
    items: [
      { label: "shell.admin.overview", segment: "overview", adminOnly: true },
      { label: "shell.products.products", segment: "products" },
      {
        label: "shell.admin.members",
        segment: "members",
        group: "shell.admin.groupPeople",
        adminOnly: true,
      },
      {
        label: "shell.admin.registeredBots",
        segment: "registered-bots",
        under: "members",
        adminOnly: true,
      },
      { label: "shell.bots.bots", segment: "agents", adminOnly: true },
      {
        label: "shell.admin.permissions",
        segment: "permissions",
        group: "shell.admin.groupAccess",
        adminOnly: true,
      },
      {
        label: "shell.admin.projects",
        segment: "projects",
        under: "permissions",
        adminOnly: true,
      },
      { label: "shell.admin.audit", segment: "audit", adminOnly: true },
      {
        label: "shell.admin.connectors",
        segment: "connectors",
        group: "shell.admin.groupRunning",
        adminOnly: true,
      },
      {
        label: "shell.admin.settings",
        segment: "settings",
        group: "shell.admin.groupOrganization",
        adminOnly: true,
      },
    ],
  },
];

/** Every entry, the upper group first. */
export const SHELL_MENU: readonly ShellEntry[] = [...MY_MENU, ...ORG_MENU];

/**
 * The sections of an entry the caller sees: not those the server
 * denies, and an administrator's to administrators alone. A role that
 * was not
 * read, or not yet, is not an administrator's.
 */
export function shownItems(
  entry: ShellEntry,
  role: OrgRole | null,
  hidden: ReadonlySet<string>,
): readonly ShellItem[] {
  return flatItems(entry.items).filter(
    (item) => !hidden.has(item.segment) && offered(item, role),
  );
}

/**
 * The items the menu draws for an entry, the first its own row and the
 * rest those under it.
 */
export function menuItems(
  entry: ShellEntry,
  role: OrgRole | null,
  hidden: ReadonlySet<string>,
): readonly ShellItem[] {
  const shown = shownItems(entry, role, hidden);
  // The Teams screen holds its people and bots itself. A member who has
  // no such screen keeps the pages under the row.
  if (shown[0]?.segment === "teams") return shown.slice(0, 1);
  return shown.filter((item, at) => at === 0 || item.under === undefined);
}

// Whether the role's menu holds the item.
function offered(item: ShellItem, role: OrgRole | null | undefined): boolean {
  return mayAdminister(role) ? !item.memberOnly : !item.adminOnly;
}

/**
 * The roles that may open Admin. A role that was not read opens
 * nothing: Admin is shown once the caller is known to administer.
 */
export function mayAdminister(role: OrgRole | null | undefined): boolean {
  return role === "owner" || role === "admin";
}

/** Every item of a list, each parent followed by the lists under it. */
export function flatItems(items: readonly ShellItem[]): readonly ShellItem[] {
  return items.flatMap((item) => [item, ...flatItems(item.children ?? [])]);
}

/**
 * The menu entry a section belongs to, or none on the organization's
 * landing page, where the menu itself is the first screen. A section
 * two entries hold belongs to the one the role's menu lists it under.
 */
export function entryOf(
  segment: string,
  role?: OrgRole | null,
): ShellEntry | undefined {
  if (segment === "") return undefined;
  const holds = (entry: ShellEntry) =>
    flatItems(entry.items).filter((item) => item.segment === segment);
  return (
    SHELL_MENU.find((entry) =>
      holds(entry).some((item) => offered(item, role)),
    ) ?? SHELL_MENU.find((entry) => holds(entry).length > 0)
  );
}

/** The URL of one of an entry's list items. */
export function itemHref(org: string, item: ShellItem): string {
  return orgHref(org, item.segment);
}
