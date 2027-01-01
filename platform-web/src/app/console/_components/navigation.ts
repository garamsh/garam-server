import {
  BookOpen,
  Bot,
  FolderGit2,
  House,
  ListChecks,
  Mail,
  NotebookText,
  MessagesSquare,
  Package,
  Plug,
  ScrollText,
  Settings,
  ShieldCheck,
  UserRound,
  UsersRound,
  type LucideIcon,
} from "lucide-react";

import type { MessageKey } from "@/lib/messages";

import type { OrgRole } from "./role-label";

/** An organization as the console shows it: its slug and name, never its GRN. */
export type ConsoleOrg = {
  slug: string;
  name: string;
  /** The caller's role in it; absent where garam did not say. */
  role?: OrgRole;
};

/** One entry of the org-scoped navigation. */
export type ConsoleSection = {
  /** Path segment below the organization; empty for Home. */
  segment: string;
  /** The catalogue key of the section's name. */
  label: MessageKey;
  icon: LucideIcon;
  /** Present on a section with no screen of its own to go to. */
  unlisted?: true;
  /**
   * The actions reading what the section lists. The sidebar's menu leaves the
   * section out where the server denies every one; Home has none and is
   * always listed.
   */
  reads?: readonly string[];
  /**
   * Present on a section whose entries each have a page of their own
   * below it. A section whose identifiers may be `NEW_ITEM` itself has
   * no create page, so that segment stays an entry's.
   */
  items?: ConsoleItems;
  /**
   * Present on a section whose entries sit one level down, under one of
   * these segments. A group has no page of its own.
   */
  groups?: readonly (ConsoleItems & { segment: string })[];
};

/** What sits below an entry's page. */
export type ConsoleItems = {
  /** Pages below an entry's own page, each a segment of its own. */
  pages?: readonly ConsoleItemPage[];
  /**
   * Present where an entry holds entries of its own, each with a
   * page of its own below the entry's.
   */
  children?: true;
};

/** A page below one entry's page, such as an operator's setup. */
export type ConsoleItemPage = { segment: string };

/** The segment below an item section that opens its create page. */
export const NEW_ITEM = "new";

/** The org-scoped sections. */
export const CONSOLE_SECTIONS: readonly ConsoleSection[] = [
  { segment: "", label: "nav.home", icon: House },
  {
    // The list is the members screen's; a project keeps its page.
    segment: "projects",
    unlisted: true,
    label: "nav.projects",
    icon: FolderGit2,
    reads: ["iam:project.read"],
    items: {},
  },
  {
    // What the organization's bots finished and what waits (garam ADR-0490).
    segment: "work",
    label: "console.menu.work",
    icon: ListChecks,
    reads: ["iam:bot.read"],
  },
  {
    segment: "agents",
    label: "nav.bots",
    icon: Bot,
    reads: ["iam:bot.read"],
    items: {},
  },
  {
    // The personal bots members registered with the organization
    // (ADR-0251), each with where it runs and its isolation.
    segment: "registered-bots",
    label: "nav.registeredBots",
    icon: Bot,
    reads: ["iam:bot.read"],
    items: {},
  },
  {
    segment: "people",
    label: "nav.people",
    icon: UserRound,
    reads: ["iam:org.member-list"],
    items: {},
  },
  {
    // Its one page below the list is the add member form.
    segment: "members",
    label: "nav.members",
    icon: UserRound,
    reads: ["iam:org.member-list"],
    items: {},
  },
  {
    // The mail an administrator sent to every member (ADR-0282). Reading
    // one's own mail asks for no permission of its own; the section is
    // listed to whoever may read the organization, which every member may.
    segment: "mail",
    label: "nav.mail",
    icon: Mail,
    reads: ["iam:org.read"],
  },
  {
    // What the organization's members and bots say to each other (ADR-0274).
    segment: "chat",
    label: "nav.chat",
    icon: MessagesSquare,
    reads: ["iam:chat.read"],
    items: {},
  },
  {
    // The organization's tree of folders and pages (ADR-0287, ADR-0288).
    segment: "cowork",
    label: "nav.cowork",
    icon: NotebookText,
    reads: ["iam:document.read"],
    items: {},
  },
  {
    // The products an organization makes and sells (ADR-0266).
    segment: "products",
    label: "nav.products",
    icon: Package,
    reads: ["iam:product.read"],
    items: {},
  },
  {
    segment: "teams",
    label: "nav.groups",
    icon: UsersRound,
    reads: ["iam:group.read"],
    items: {},
  },
  {
    segment: "settings",
    label: "nav.settings",
    icon: Settings,
    reads: ["iam:org.read"],
    // The company's data and, below it, what one file of it lacks.
    items: { children: true },
  },
  {
    // What the organization's bots are told to follow (garam ADR-0429),
    // listed to who may apply it: the action applying asks for.
    segment: "skills",
    label: "nav.skills",
    icon: BookOpen,
    reads: ["iam:bot.configure"],
    items: {},
  },
  {
    // What the organization's bots connect through (ADR-0387): the
    // services they use and the clusters they run on, on one screen.
    segment: "connectors",
    label: "nav.connectors",
    icon: Plug,
    reads: [
      "iam:org.read",
      "iam:operator.read",
      "iam:bot.read",
      "iam:app.read",
    ],
    groups: [
      // A cluster's identifier is typed, and `connect` is its setup and
      // `keys` reserved beside it; both sit below an identifier, so
      // neither takes one (ADR-0074).
      { segment: "clusters", pages: [{ segment: "connect" }] },
      // An installation is named by its app's slug, and each of its
      // instances by the identifier garam minted (ADR-0192).
      { segment: "services", children: true },
    ],
  },
  {
    segment: "permissions",
    label: "nav.permissions",
    icon: ShieldCheck,
    reads: ["iam:policy.read"],
    // A policy's identifier is the platform's `p-` or `link-` one, so
    // `new` takes none; `new-version` sits below an identifier.
    items: {
      pages: [{ segment: "new-version" }],
    },
  },
  {
    segment: "audit",
    label: "nav.audit",
    icon: ScrollText,
    reads: ["iam:audit.read"],
  },
];

/**
 * Where a console pathname sits in the console's structure. `item` is
 * the segment below a section that has item pages: `NEW_ITEM` for its
 * create page, or an entry's identifier.
 */
export type ConsoleLocation =
  | { kind: "orgs" }
  | { kind: "new-org" }
  | {
      kind: "org";
      org: string;
      section: ConsoleSection;
      /** The section's group the entry sits under, where it has groups. */
      group?: string;
      item?: string;
      itemPage?: ConsoleItemPage;
      /** The identifier of the entry below `item`, where the section nests entries. */
      child?: string;
    }
  | { kind: "invitation" }
  | { kind: "device" }
  | { kind: "settings"; page: MyScreen }
  | { kind: "bots" }
  | { kind: "documents" }
  | { kind: "skills" }
  | { kind: "store"; page: "browse" | "product" | "orders" | "order" }
  | { kind: "unknown" };

/**
 * The addresses of the menu's upper group (ADR-0399), which name no
 * organization in their path: the organization whose screen they show
 * goes in `?org=`.
 */
export const MY_CHAT = "/console/chat";
export const MY_INBOX = "/console/inbox";
export const MY_BOTS = "/console/bots";
export const MY_DOCUMENTS = "/console/documents";
export const MY_SKILLS = "/console/skills";

/**
 * The settings of the signed-in person the console draws, each at
 * `/console/settings/<screen>`: those of the app's that need no PC.
 */
export const MY_SCREENS = ["profile", "notifications", "look"] as const;
export type MyScreen = (typeof MY_SCREENS)[number];

/** The sections whose address is one of the upper group's. */
const UPPER_SECTIONS: Record<string, string> = {
  chat: MY_CHAT,
  mail: MY_INBOX,
};

/**
 * The URL of a section inside an organization; "" is Home. A segment
 * may carry a query, which goes along.
 */
export function orgHref(org: string, segment: string): string {
  const [path, query] = segment.split("?");
  const upper = UPPER_SECTIONS[path];
  if (upper) {
    const params = new URLSearchParams(query);
    params.delete("org");
    const rest = params.toString();
    return `${upper}?org=${encodeURIComponent(org)}${rest && `&${rest}`}`;
  }
  return segment ? `/console/orgs/${org}/${segment}` : `/console/orgs/${org}`;
}

/**
 * Where a chat opens: the Chat page with that conversation. It is here,
 * not beside the client row that draws it, so a server page can call it.
 */
export function chatHref(org: string, withGrn: string): string {
  return `${orgHref(org, "chat")}&with=${encodeURIComponent(withGrn)}`;
}

/**
 * Reads the shell's position out of the pathname. The shell renders in
 * a layout, which does not re-render on navigation, so every part that
 * marks the current route derives it from the live pathname instead.
 */
export function parseConsolePath(
  pathname: string,
  search?: { get: (name: string) => string | null } | null,
): ConsoleLocation {
  const segments = pathname.split("/").filter(Boolean);
  // The server draws an upper group's address as the page it is
  // rewritten to, and the browser as the address itself; both read the
  // same.
  if (segments[0] === "console") {
    const [, first, ...below] = segments;
    if (first === "chat" || first === "inbox") {
      const org = search?.get("org");
      const segment = first === "chat" ? "chat" : "mail";
      const section = CONSOLE_SECTIONS.find((item) => item.segment === segment);
      return org && section && below.length === 0
        ? { kind: "org", org, section }
        : { kind: "unknown" };
    }
    if (first === "bots" && below.length === 0) return { kind: "bots" };
    if (first === "skills" && below.length === 0) return { kind: "skills" };
    if ((first === "documents" || first === "shared") && below.length <= 1) {
      return { kind: "documents" };
    }
  }
  if (segments[0] === "console" && segments[1] === "store") {
    return storeLocation(segments.slice(2));
  }
  if (segments[0] !== "console" || segments.length > 7) {
    return { kind: "unknown" };
  }
  if (segments[1] === "invitations") return { kind: "invitation" };
  if (segments.length === 2 && segments[1] === "device") {
    return { kind: "device" };
  }
  if (segments.length === 3 && segments[1] === "settings") {
    const page = MY_SCREENS.find((screen) => screen === segments[2]);
    return page ? { kind: "settings", page } : { kind: "unknown" };
  }
  if (segments[1] !== "orgs") return { kind: "unknown" };
  if (segments.length === 2) return { kind: "orgs" };
  if (segments[2] === "new") return { kind: "new-org" };

  const segment = segments.length >= 4 ? segments[3] : "";
  const section = CONSOLE_SECTIONS.find((item) => item.segment === segment);
  if (!section) return { kind: "unknown" };
  const org = segments[2];
  const below = segments.slice(4);
  if (below.length === 0) return { kind: "org", org, section };
  if (section.groups) {
    const [name, ...rest] = below;
    const group = section.groups.find((each) => each.segment === name);
    const entry = group && entryLocation(group, rest);
    return entry
      ? { kind: "org", org, section, group: name, ...entry }
      : { kind: "unknown" };
  }
  // A product's order, which the maker reads below the product.
  if (below.length === 3) {
    return segment === "products" && below[1] === "orders"
      ? { kind: "org", org, section, item: below[0] }
      : { kind: "unknown" };
  }
  const entry = section.items && entryLocation(section.items, below);
  return entry ? { kind: "org", org, section, ...entry } : { kind: "unknown" };
}

/** An entry's page, or one below it, out of the segments naming it. */
function entryLocation(
  items: ConsoleItems,
  [item, below, ...more]: string[],
): { item: string; itemPage?: ConsoleItemPage; child?: string } | undefined {
  if (item === undefined || more.length > 0) return undefined;
  if (below === undefined) return { item };
  if (items.children) return { item, child: below };
  const itemPage = items.pages?.find((page) => page.segment === below);
  return itemPage && { item, itemPage };
}

/** The Store's pages below `/console/store` (ADR-0272). */
function storeLocation(rest: string[]): ConsoleLocation {
  if (rest.length === 0) return { kind: "store", page: "browse" };
  if (rest.length === 2 && rest[0] === "products") {
    return { kind: "store", page: "product" };
  }
  if (rest.length === 1 && rest[0] === "orders") {
    return { kind: "store", page: "orders" };
  }
  if (rest.length === 2 && rest[0] === "orders") {
    return { kind: "store", page: "order" };
  }
  return { kind: "unknown" };
}

/**
 * Whether the location is inside an organization the caller's list,
 * read in full, does not hold. A list the API did not answer (`null`)
 * says nothing either way.
 */
export function isUnknownOrg(
  location: ConsoleLocation,
  orgs: readonly ConsoleOrg[] | null,
): boolean {
  return (
    location.kind === "org" &&
    orgs !== null &&
    !orgs.some((org) => org.slug === location.org)
  );
}
