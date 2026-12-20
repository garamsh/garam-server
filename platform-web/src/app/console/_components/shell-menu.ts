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
  /** Opens the second group, set a little apart from the first. */
  apart?: boolean;
};

/**
 * The organization's menu (ADR-0354): the desktop app's four first,
 * Chat, Inbox, Cowork and Bots, then Products and People apart below
 * them, and Admin at the bottom, each with its icon from mockup 14's
 * Lucide board. The web keeps no Inbox of its own: the entry opens the
 * organization's first page, whose first box is what waits on the
 * caller.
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
    home: "",
    items: [{ label: "shell.menu.inbox", segment: "" }],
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
    items: [
      { label: "shell.menu.people", segment: "people" },
      { label: "shell.mail.mail", segment: "mail" },
    ],
  },
  {
    id: "admin",
    label: "shell.menu.admin",
    icon: Settings,
    home: "overview",
    adminOnly: true,
    items: [
      { label: "shell.admin.overview", segment: "overview" },
      { label: "shell.admin.members", segment: "members" },
      { label: "shell.admin.bots", segment: "registered-bots" },
      {
        label: "shell.admin.settings",
        segment: "settings",
        children: [
          { label: "shell.admin.groups", segment: "teams" },
          { label: "shell.admin.projects", segment: "projects" },
          { label: "shell.admin.places", segment: "places" },
          { label: "shell.admin.apps", segment: "apps" },
          { label: "shell.admin.connections", segment: "connections" },
          { label: "shell.admin.permissions", segment: "permissions" },
          { label: "shell.admin.audit", segment: "audit" },
        ],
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
