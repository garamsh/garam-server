import {
  Bot,
  Inbox,
  LayoutGrid,
  MessagesSquare,
  Package,
  Settings,
  Users,
  type LucideIcon,
} from "lucide-react";

import type { MessageKey } from "@/lib/messages";

import { orgHref } from "./navigation";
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
};

/** One entry of an organization's menu (mockup 8, decision 3). */
export type ShellEntry = {
  id: "chat" | "inbox" | "cowork" | "bots" | "people" | "products" | "admin";
  label: MessageKey;
  icon: LucideIcon;
  /** The page the entry opens. */
  home: string;
  /** What its list column holds once it is opened. */
  items: readonly ShellItem[];
  /** The action at the end of the list column's top row. */
  action?: { label: MessageKey; segment: string };
  /** Shown to administrators only (decision 3). */
  adminOnly?: boolean;
  /** Always unfolded, with no fold button, wherever the page on screen is. */
  expanded?: boolean;
  /** Opens the second group, set a little apart from the first. */
  apart?: boolean;
};

/**
 * The organization's menu (ADR-0354): the desktop app's four first,
 * Chat, Inbox, Cowork and Bots, then Products and People apart below
 * them, and Admin at the bottom, each with its icon from mockup 14's
 * Lucide board. The web's Inbox is the mail the organization sent its
 * members (ADR-0358); the organization's first page, its today, belongs
 * to no entry.
 */
export const SHELL_MENU: readonly ShellEntry[] = [
  {
    id: "chat",
    label: "shell.menu.chat",
    icon: MessagesSquare,
    home: "chat",
    items: [{ label: "shell.chat.chat", segment: "chat" }],
    action: { label: "chat.new", segment: "chat?new=1" },
  },
  {
    id: "inbox",
    label: "shell.menu.inbox",
    icon: Inbox,
    home: "mail",
    items: [{ label: "shell.menu.inbox", segment: "mail" }],
  },
  {
    id: "cowork",
    label: "shell.menu.cowork",
    icon: LayoutGrid,
    home: "cowork",
    items: [{ label: "shell.cowork.cowork", segment: "cowork" }],
  },
  {
    id: "bots",
    label: "shell.menu.bots",
    icon: Bot,
    home: "agents",
    items: [{ label: "shell.bots.bots", segment: "agents" }],
    action: { label: "shell.bots.new", segment: "agents/new" },
  },
  {
    id: "products",
    label: "shell.menu.products",
    icon: Package,
    home: "products",
    items: [{ label: "shell.products.products", segment: "products" }],
    apart: true,
  },
  {
    id: "people",
    label: "shell.menu.people",
    icon: Users,
    home: "people",
    items: [{ label: "shell.menu.people", segment: "people" }],
  },
  {
    id: "admin",
    label: "shell.menu.admin",
    icon: Settings,
    home: "overview",
    adminOnly: true,
    expanded: true,
    items: [
      { label: "shell.admin.overview", segment: "overview" },
      {
        label: "shell.admin.members",
        segment: "members",
        group: "shell.admin.groupPeople",
      },
      {
        label: "shell.admin.registeredBots",
        segment: "registered-bots",
        under: "members",
      },
      { label: "shell.admin.teams", segment: "teams" },
      {
        label: "shell.admin.permissions",
        segment: "permissions",
        group: "shell.admin.groupAccess",
      },
      {
        label: "shell.admin.projects",
        segment: "projects",
        under: "permissions",
      },
      { label: "shell.admin.audit", segment: "audit" },
      {
        label: "shell.admin.clusters",
        segment: "clusters",
        group: "shell.admin.groupRunning",
      },
      { label: "shell.admin.apps", segment: "apps" },
      {
        label: "shell.admin.connections",
        segment: "connections",
        under: "apps",
      },
      {
        label: "shell.admin.settings",
        segment: "settings",
        group: "shell.admin.groupOrganization",
      },
    ],
  },
];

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
 * landing page, where the menu itself is the first screen.
 */
export function entryOf(segment: string): ShellEntry | undefined {
  if (segment === "") return undefined;
  return SHELL_MENU.find((entry) =>
    flatItems(entry.items).some((item) => item.segment === segment),
  );
}

/** The URL of one of an entry's list items. */
export function itemHref(org: string, item: ShellItem): string {
  return orgHref(org, item.segment);
}
