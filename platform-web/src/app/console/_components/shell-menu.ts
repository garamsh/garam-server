import {
  BookOpen,
  Bot,
  FileText,
  Inbox,
  NotebookText,
  MessageCircle,
  Users,
  type LucideIcon,
} from "lucide-react";

import type { MessageKey } from "@/lib/messages";

import { MY_BOTS, MY_DOCUMENTS, MY_SKILLS, orgHref } from "./navigation";
import type { OrgRole } from "./org-role";

/** One list of a menu entry: where it leads and what it is called. */
export type ShellItem = {
  label: MessageKey;
  /** The section below the organization; "" is its landing page. */
  segment: string;
  /** The lists one level down under this item, shown beneath it. */
  children?: readonly ShellItem[];
  /**
   * The item whose row stands for this page: it has no row of its own,
   * and its parent's row is marked while it is on screen.
   */
  under?: string;
};

/** An entry of the menu (ADR-0399). */
export type ShellEntry = {
  id: "chat" | "inbox" | "bots" | "documents" | "skills" | "teams" | "cowork";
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
  {
    id: "skills",
    label: "skills.title",
    icon: BookOpen,
    href: MY_SKILLS,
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
      // The Teams screen lists the bots, so they have no row of their
      // own; their pages mark Teams.
      { label: "shell.bots.bots", segment: "agents", under: "teams" },
      { label: "console.menu.work", segment: "work" },
      { label: "shell.menu.people", segment: "people" },
    ],
  },
  {
    id: "cowork",
    label: "shell.menu.cowork",
    icon: NotebookText,
    items: [{ label: "shell.cowork.cowork", segment: "cowork" }],
  },
];

/** Every entry, the upper group first. */
export const SHELL_MENU: readonly ShellEntry[] = [...MY_MENU, ...ORG_MENU];

/** The sections of an entry, less those the server denies the caller. */
export function shownItems(
  entry: ShellEntry,
  hidden: ReadonlySet<string>,
): readonly ShellItem[] {
  return flatItems(entry.items).filter((item) => !hidden.has(item.segment));
}

/**
 * The items the menu draws for an entry, the first its own row and the
 * rest those under it.
 */
export function menuItems(
  entry: ShellEntry,
  hidden: ReadonlySet<string>,
): readonly ShellItem[] {
  const shown = shownItems(entry, hidden);
  // The Teams screen holds its people and bots itself. Where garam
  // denies it, the pages under the row stay.
  if (shown[0]?.segment === "teams") return shown.slice(0, 1);
  return shown.filter((item, at) => at === 0 || item.under === undefined);
}

/**
 * The roles that administer an organization. A role that was not read
 * administers nothing.
 */
export function mayAdminister(role: OrgRole | null | undefined): boolean {
  return role === "owner" || role === "admin";
}

/** Every item of a list, each parent followed by the lists under it. */
export function flatItems(items: readonly ShellItem[]): readonly ShellItem[] {
  return items.flatMap((item) => [item, ...flatItems(item.children ?? [])]);
}

/**
 * The menu entry a section belongs to, or none where no entry lists it:
 * the organization's landing page and the screens of the settings.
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
