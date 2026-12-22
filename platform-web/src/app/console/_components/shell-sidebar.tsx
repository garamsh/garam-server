"use client";

import {
  Check,
  ChevronDown,
  ChevronsUpDown,
  Menu,
  Package,
  Plus,
  Receipt,
  Store,
  UserRound,
} from "lucide-react";
import { useSearchParams } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import { cn } from "@garam/design/lib/utils";
import { UnreadDot } from "@garam/design/components/unread-dot";
import { Button } from "@garam/design/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@garam/design/ui/tooltip";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetTitle,
  SheetTrigger,
} from "@garam/design/ui/sheet";
import { useLast } from "@/hooks/use-last";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatList } from "./chat-list";
import { YoursBadge } from "./tasks/yours-badge";
import { OPEN_PALETTE } from "./command-palette";
import { CoworkRowActions } from "./cowork/row-actions";
import { CoworkColumn } from "./cowork/tree-column";
import { useShellCowork } from "./cowork/report";
import { IntentLink } from "./intent-link";
import {
  MY_CHAT,
  MY_DOCUMENTS,
  MY_INBOX,
  chatHref,
  isUnknownOrg,
  orgHref,
  type ConsoleOrg,
} from "./navigation";
import type { OrgRole } from "./org-role";
import {
  rememberChosen,
  useConsoleLocation,
  useMenuOrg,
  useMyChats,
  useOrgShell,
} from "./org-shell";
import { OrgTile } from "./org-tile";
import { SearchButton } from "./search-button";
import { PresenceBeat } from "./presence-beat";
import {
  MY_MENU,
  ORG_MENU,
  entryOf,
  itemHref,
  shownItems,
  type ShellEntry,
  type ShellItem,
} from "./shell-menu";
import { AppSettingsMenu, UserMenu } from "./user-menu";

type Props = {
  orgs: readonly ConsoleOrg[] | null;
  nickname: string | null;
  /** The organization a screen of none shows the menu of. */
  chosen?: string | null;
};

/** Called when a link of the sidebar is followed, to close its sheet. */
type Navigate = { onNavigate?: () => void };

/**
 * One row of the sidebar. The page on screen is marked by the one row
 * that leads to it (`aria-current`), in the accent colour.
 */
const ROW =
  "flex h-8.5 max-md:h-11 min-w-0 items-center gap-2.5 rounded-md px-2 text-sm text-sidebar-foreground outline-none transition-colors duration-150 hover:bg-sidebar-accent active:bg-sidebar-accent/70 focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-medium aria-[current=page]:text-sidebar-accent-foreground has-data-[pending=true]:bg-sidebar-accent has-data-[pending=true]:font-medium has-data-[pending=true]:text-sidebar-accent-foreground";

const ICON = "size-4 shrink-0 text-muted-foreground";

/**
 * The organization the menu's lower group belongs to (ADR-0399): its
 * tile and name open its first page, the chevrons the list of the
 * caller's organizations, and `+` joins or creates one.
 */
function OrgSwitcher({ orgs, chosen = null, onNavigate }: Props & Navigate) {
  const t = useTranslator();
  const location = useConsoleLocation();
  const active = useMenuOrg(chosen);
  const current = orgs?.find((org) => org.slug === active);
  const name = current?.name ?? active;

  return (
    <div className="flex items-center px-2 pt-2.5 pb-2">
      {name === null ? (
        <IntentLink
          href="/console/orgs"
          onClick={onNavigate}
          className={cn(ROW, "h-9 flex-1 text-muted-foreground")}
        >
          <Plus aria-hidden className="size-4 shrink-0" />
          <span className="truncate">{t("shell.addOrg")}</span>
        </IntentLink>
      ) : (
        <>
          <IntentLink
            href={orgHref(active!, "")}
            onClick={onNavigate}
            aria-label={t("shell.orgHome", { name })}
            aria-current={
              location.kind === "org" && location.section.segment === ""
                ? "page"
                : undefined
            }
            className={cn(
              ROW,
              "h-9 flex-1 gap-2 aria-[current=page]:bg-transparent",
            )}
          >
            <OrgTile name={name} org={active!} size="md" />
            <span className="min-w-0 flex-1 truncate font-semibold">
              {name}
            </span>
          </IntentLink>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className="max-md:h-11 max-md:w-8"
                aria-label={t("shell.switchOrg", { name })}
                title={t("shell.switchOrg", { name })}
              >
                <ChevronsUpDown aria-hidden />
              </Button>
            </DropdownMenuTrigger>
            {/* Over the row, from the window's left edge. */}
            <DropdownMenuContent
              align="end"
              collisionPadding={8}
              className="w-75"
            >
              {orgs?.map((org) => (
                <DropdownMenuItem key={org.slug} asChild className="h-9">
                  <IntentLink
                    href={`/console/orgs/${org.slug}`}
                    onClick={() => {
                      rememberChosen(org.slug);
                      onNavigate?.();
                    }}
                    // The organization, not the page: the menu's row
                    // marks the page, and only it.
                    aria-current={org.slug === active ? "true" : undefined}
                  >
                    <OrgTile name={org.name} org={org.slug} size="sm" />
                    <span className="flex-1 truncate">{org.name}</span>
                    {org.slug === active && <Check aria-hidden />}
                  </IntentLink>
                </DropdownMenuItem>
              ))}
              {orgs && orgs.length > 0 && <DropdownMenuSeparator />}
              <DropdownMenuItem asChild>
                <IntentLink href="/console/orgs" onClick={onNavigate}>
                  <Plus />
                  {t("shell.addOrg")}
                </IntentLink>
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
          <Button
            asChild
            variant="ghost"
            size="icon-sm"
            className="max-md:h-11 max-md:w-8"
          >
            <IntentLink
              href="/console/orgs"
              onClick={onNavigate}
              aria-label={t("shell.addOrg")}
              title={t("shell.addOrg")}
            >
              <Plus />
            </IntentLink>
          </Button>
        </>
      )}
    </div>
  );
}

/** One list under an entry, then the lists one level down under it. */
function ItemRow({
  item,
  org,
  current,
  hidden,
  depth,
  onNavigate,
}: {
  item: ShellItem;
  org: string;
  current: string;
  hidden: ReadonlySet<string>;
  depth: number;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const children = (item.children ?? []).filter(
    (child) => !hidden.has(child.segment),
  );
  return (
    <li>
      {item.group && !hidden.has(item.segment) && (
        <p className="px-2 pt-2.5 pb-1 text-caption font-medium text-muted-foreground">
          {t(item.group)}
        </p>
      )}
      {!hidden.has(item.segment) && (
        <IntentLink
          href={itemHref(org, item)}
          onClick={onNavigate}
          aria-current={current === item.segment ? "page" : undefined}
          className={ROW}
          style={{ paddingLeft: `${0.5 + depth * 0.75}rem` }}
        >
          <span className="truncate">{t(item.label)}</span>
        </IntentLink>
      )}
      {children.length > 0 && (
        <ul className="flex flex-col gap-px">
          {children.map((child) => (
            <ItemRow
              key={child.segment}
              item={child}
              org={org}
              current={current}
              hidden={hidden}
              depth={depth + 1}
              onNavigate={onNavigate}
            />
          ))}
        </ul>
      )}
    </li>
  );
}

/** What an entry holds one level down, or null for a single page. */
function useSublist(entry: ShellEntry, shown: readonly ShellItem[]) {
  const cowork = useShellCowork();
  if (entry.id === "chat") return "chat" as const;
  // Cowork's tree is the Cowork route's to read; elsewhere Cowork is
  // one page.
  if (entry.id === "cowork") return cowork ? ("cowork" as const) : null;
  // An entry whose one list is its own page holds nothing further.
  return shown.length > 1 ? shown : null;
}

/** The section an entry's row opens: the first the caller sees. */
function homeOf(entry: ShellEntry, shown: readonly ShellItem[]) {
  return (shown[0] ?? entry.items[0])?.segment ?? "";
}

/** The addresses whose pages report what the menu is drawn from. */
const REPORTING: ReadonlySet<string> = new Set([
  "org",
  "orgs",
  "bots",
  "documents",
  "sessions",
  "store",
]);

/** Where an entry's row leads; `org` is null for a caller in none. */
function entryHref(
  entry: ShellEntry,
  org: string | null,
  shown: readonly ShellItem[],
): string {
  if (entry.href) return entry.href;
  if (org !== null) return orgHref(org, homeOf(entry, shown));
  // In no organization there are only the person's own rows, whose
  // pages say so.
  if (entry.id === "chat") return MY_CHAT;
  if (entry.id === "inbox") return MY_INBOX;
  return MY_DOCUMENTS;
}

function EntryNode({
  entry,
  org,
  role,
  hidden,
  held = false,
  onNavigate,
}: {
  entry: ShellEntry;
  org: string | null;
  role: OrgRole | null;
  hidden: ReadonlySet<string>;
  /** Kept out of sight while the list above it is on its way. */
  held?: boolean;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const location = useConsoleLocation();
  const shell = useOrgShell(org);
  const chats = useMyChats(org);
  const openChat = useSearchParams().get("with");
  const inChat = openChat !== null;
  const shown = shownItems(entry, role, hidden);
  const sublist = useSublist(entry, shown);
  const segment = location.kind === "org" ? location.section.segment : null;
  // The entry that holds the page on screen is the one unfolded.
  const open =
    segment === null
      ? location.kind === entry.id
      : entryOf(segment)?.id === entry.id;
  const unfolded = open && sublist !== null && org !== null;
  // A chat on screen is marked on its own row under Chat.
  const current =
    open &&
    (sublist === null ||
      segment === null ||
      segment === homeOf(entry, shown)) &&
    !(sublist === "chat" && inChat);
  const label = t(entry.label);
  const action =
    unfolded &&
    sublist === "chat" &&
    entry.action &&
    !hidden.has(entry.action.segment) &&
    shell?.chats?.bots !== false
      ? entry.action
      : undefined;

  return (
    <li className={held ? "invisible" : undefined}>
      <div className="relative">
        <IntentLink
          href={entryHref(entry, org, shown)}
          onClick={onNavigate}
          aria-current={current ? "page" : undefined}
          className={cn(
            ROW,
            open && "font-medium text-sidebar-accent-foreground",
            unfolded && sublist !== "chat" && "pr-8",
            action && "pr-8 max-md:pr-13",
            unfolded && sublist === "cowork" && "pr-22 max-md:pr-32",
          )}
        >
          <entry.icon aria-hidden className={ICON} />
          <span className="flex-1 truncate">{label}</span>
          {entry.id === "chat" && !unfolded && !!shell?.chats?.unread && (
            // The count over every conversation, not the first page's;
            // unfolded, each chat carries its own.
            <UnreadDot
              label={t("chat.unread", { count: shell.chats.unread })}
            />
          )}
          {entry.id === "inbox" && <YoursBadge />}
        </IntentLink>
        {action && org !== null && (
          <IntentLink
            // Over the chat that is open, where leaving the dialog
            // goes back to it.
            href={
              openChat !== null
                ? `${chatHref(org, openChat)}&new=1`
                : orgHref(org, action.segment)
            }
            onClick={onNavigate}
            aria-label={t(action.label)}
            title={t(action.label)}
            className="absolute top-1.25 right-2 flex size-6 items-center justify-center rounded text-muted-foreground outline-none hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 max-md:top-0 max-md:size-11"
          >
            <Plus aria-hidden className="size-4" />
          </IntentLink>
        )}
        {unfolded && sublist === "cowork" && (
          <CoworkRowActions onNavigate={onNavigate} />
        )}
        {unfolded && sublist !== "chat" && (
          <ChevronDown
            aria-hidden
            className="pointer-events-none absolute top-2.25 right-2 size-4 text-muted-foreground max-md:top-3.5"
          />
        )}
      </div>
      {unfolded && (
        <div className="animate-in pt-0.5 pb-1.5 pl-4.5 duration-200 ease-out fade-in-0 slide-in-from-top-1 motion-reduce:animate-none">
          {sublist === "chat" ? (
            <ChatList org={org} chats={chats} onNavigate={onNavigate} />
          ) : sublist === "cowork" ? (
            <CoworkColumn onNavigate={onNavigate} />
          ) : (
            <ul aria-label={label} className="flex flex-col gap-px">
              {sublist
                // The entry's own row leads to its first page.
                .filter(
                  (item) =>
                    item.segment !== homeOf(entry, shown) &&
                    item.under === undefined,
                )
                .map((item) => (
                  <ItemRow
                    key={item.segment}
                    item={item}
                    org={org}
                    current={
                      entry.items.find((own) => own.segment === segment)
                        ?.under ??
                      segment ??
                      ""
                    }
                    hidden={hidden}
                    depth={0}
                    onNavigate={onNavigate}
                  />
                ))}
            </ul>
          )}
        </div>
      )}
    </li>
  );
}

/**
 * The menu as one tree (ADR-0355, ADR-0399): the person's own entries
 * above the chosen organization's, each opening its page, and the one
 * the page on screen is inside unfolded in place, and no other. A
 * caller in no organization has the upper group alone.
 */
function MenuTree({ orgs, chosen = null, onNavigate }: Props & Navigate) {
  const t = useTranslator();
  const location = useConsoleLocation();
  const menuOrg = useMenuOrg(chosen);
  const org = isUnknownOrg(location, orgs) ? null : menuOrg;
  const shell = useOrgShell(org);
  const hidden = new Set(shell?.hidden);
  const role = shell?.role ?? null;
  // A row drawn before what the page reports would move or change where
  // it leads under the pointer, so it is not drawn until the report is
  // in: the organization's rows, whose addresses follow the role, and
  // those under Chat's list while that list is unfolded and unread.
  const chats = useMyChats(org);
  const reported = org !== null && REPORTING.has(location.kind);
  const waiting = reported && shell === undefined;
  const listing =
    reported &&
    chats === undefined &&
    location.kind === "org" &&
    entryOf(location.section.segment)?.id === "chat";

  const group = (label: string, entries: readonly ShellEntry[]) => (
    <>
      <p
        aria-hidden
        className="px-2 pb-1 text-caption text-muted-foreground select-none"
      >
        {label}
      </p>
      <ul aria-label={label} className="flex flex-col gap-0.5">
        {entries
          // Kept where the server denies no list it holds.
          .filter(
            (entry) =>
              entry.items.length === 0 ||
              shownItems(entry, role, hidden).length > 0,
          )
          .map((entry) => (
            <EntryNode
              key={entry.id}
              entry={entry}
              org={org}
              role={role}
              hidden={hidden}
              held={listing && entry.id !== "chat"}
              onNavigate={onNavigate}
            />
          ))}
      </ul>
    </>
  );

  return (
    <>
      {group(t("shell.group.mine"), MY_MENU)}
      {org !== null && (
        <div className={waiting ? "invisible" : undefined}>
          <div aria-hidden className="mx-2 my-2.5 border-t" />
          {group(t("shell.group.org"), ORG_MENU)}
        </div>
      )}
    </>
  );
}

/** The store's two lists, where the store is on screen. */
function StoreMenu({ onNavigate }: Navigate) {
  const t = useTranslator();
  const location = useConsoleLocation();
  if (location.kind !== "store") return null;
  const browsing = location.page === "browse" || location.page === "product";
  return (
    <ul aria-label={t("store.title")} className="flex flex-col gap-px">
      <li>
        <IntentLink
          href="/console/store"
          onClick={onNavigate}
          aria-current={browsing ? "page" : undefined}
          className={ROW}
        >
          <Package aria-hidden className={ICON} />
          {t("store.browse")}
        </IntentLink>
      </li>
      <li>
        <IntentLink
          href="/console/store/orders"
          onClick={onNavigate}
          aria-current={!browsing ? "page" : undefined}
          className={ROW}
        >
          <Receipt aria-hidden className={ICON} />
          {t("store.yourOrders")}
        </IntentLink>
      </li>
    </ul>
  );
}

/** The account, the store and the app's settings, at the sidebar's foot. */
function Foot({ nickname, onNavigate }: Props & Navigate) {
  const t = useTranslator();
  const location = useConsoleLocation();
  return (
    <div className="flex items-center gap-1 border-t px-2 py-2">
      <div className="min-w-0 flex-1">
        <UserMenu nickname={nickname} withName />
        {location.kind === "org" && <PresenceBeat org={location.org} />}
      </div>
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              asChild
              variant="ghost"
              size="icon-sm"
              className="max-md:size-11"
            >
              <IntentLink
                href="/console/store"
                onClick={onNavigate}
                aria-label={t("store.rail")}
              >
                <Store />
              </IntentLink>
            </Button>
          </TooltipTrigger>
          <TooltipContent side="top">{t("store.rail")}</TooltipContent>
        </Tooltip>
      </TooltipProvider>
      <AppSettingsMenu />
    </div>
  );
}

function SidebarContent(props: Props & Navigate) {
  const t = useTranslator();
  return (
    <div className="flex h-full min-h-0 flex-col">
      <OrgSwitcher {...props} />
      <SearchButton />
      <nav
        aria-label={t("shell.main")}
        className="min-h-0 flex-1 overflow-y-auto px-2 pt-1 pb-4"
      >
        <MenuTree {...props} />
        <StoreMenu onNavigate={props.onNavigate} />
      </nav>
      <Foot {...props} />
    </div>
  );
}

/** What the shell read, each part as it was last where a redraw missed it. */
function useKept({ orgs, nickname, chosen }: Props): Props {
  return {
    orgs: useLast(orgs),
    nickname: useLast(nickname),
    chosen: useLast(chosen),
  };
}

/**
 * The console's one sidebar (ADR-0355): the organization and the way
 * to another at its top, search, the organization's menu as a tree, and
 * the account, the store and the app's settings at its foot. It stands
 * beside the page from 768 pixels up; below that the top bar opens it
 * as a sheet.
 */
export function ShellSidebar(read: Props) {
  const props = useKept(read);
  const t = useTranslator();
  return (
    <aside
      aria-label={t("shell.sidebar")}
      className="sticky top-0 hidden h-svh w-65 shrink-0 flex-col border-r bg-sidebar md:flex"
    >
      <SidebarContent {...props} />
    </aside>
  );
}

/** The bar that holds the sidebar's sheet where there is no room for it. */
export function ShellTopBar(read: Props) {
  const props = useKept(read);
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  // Closed for the palette: focus goes to the palette, not back to the
  // sheet's button.
  const toPalette = useRef(false);
  const location = useConsoleLocation();
  // The palette is a dialog of its own; the sheet gives way to it
  // rather than stay open under it.
  useEffect(() => {
    function onOpen() {
      toPalette.current = true;
      setOpen(false);
    }
    window.addEventListener(OPEN_PALETTE, onOpen);
    return () => window.removeEventListener(OPEN_PALETTE, onOpen);
  }, []);
  const menuOrg = useMenuOrg(props.chosen ?? null);
  // On Chat the page is the list of chats, so the bar titles it.
  const shell = useOrgShell(menuOrg);
  const chatOf =
    location.kind === "org" && location.section.segment === "chat"
      ? location.org
      : null;
  const own =
    location.kind === "bots"
      ? t("shell.menu.mybots")
      : location.kind === "documents"
        ? t("shell.menu.documents")
        : location.kind === "org" && location.section.segment === "mail"
          ? t("shell.menu.inbox")
          : null;
  const name = chatOf
    ? t("chat.title")
    : own
      ? own
      : location.kind === "org"
        ? (props.orgs?.find((org) => org.slug === location.org)?.name ??
          location.org)
        : location.kind === "store"
          ? t("store.title")
          : "garam";
  return (
    <div className="sticky top-0 z-30 flex h-12 shrink-0 items-center gap-2 border-b bg-background/95 px-2 backdrop-blur group-has-[[data-thread]]/console:hidden md:hidden">
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-11"
            aria-label={t("shell.sidebar")}
            data-sidebar-trigger=""
          >
            <Menu />
          </Button>
        </SheetTrigger>
        {/* The sheet closes from outside it and on Escape; its own close
            button would sit over the organization's +. */}
        <SheetContent
          side="left"
          showCloseButton={false}
          onCloseAutoFocus={(event) => {
            if (!toPalette.current) return;
            toPalette.current = false;
            event.preventDefault();
          }}
          className="gap-0 bg-sidebar p-0 data-[side=left]:w-75"
        >
          <SheetTitle className="sr-only">{t("shell.sidebar")}</SheetTitle>
          <SheetDescription className="sr-only">
            {t("shell.sidebar")}
          </SheetDescription>
          <SidebarContent {...props} onNavigate={() => setOpen(false)} />
          {/* Out of sight, where a screen reader and a keyboard reach
              it; on screen only while it has the focus. */}
          <SheetClose className="sr-only rounded-md bg-background px-3 py-2 text-sm focus-visible:not-sr-only focus-visible:absolute focus-visible:right-2 focus-visible:bottom-16 focus-visible:ring-3 focus-visible:ring-ring/50">
            {t("shell.closeSidebar")}
          </SheetClose>
        </SheetContent>
      </Sheet>
      <span className="min-w-0 flex-1 truncate font-semibold">{name}</span>
      {chatOf && shell?.chats?.bots !== false && (
        <Button asChild variant="ghost" size="icon" className="size-11">
          <IntentLink
            href={orgHref(chatOf, "chat?new=1")}
            aria-label={t("chat.new")}
          >
            <Plus />
          </IntentLink>
        </Button>
      )}
    </div>
  );
}

/**
 * The sidebar's frame while the organizations and the session are read.
 * On a narrow screen it holds the top bar's 48 pixels, so the page does
 * not move down when the bar arrives.
 */
export function ShellSidebarFallback() {
  return (
    <>
      <div
        aria-hidden
        className="sticky top-0 h-12 shrink-0 border-b bg-background md:hidden"
      />
      <div
        aria-hidden
        className="sticky top-0 hidden h-svh w-65 shrink-0 flex-col border-r bg-sidebar md:flex"
      >
        <div className="flex items-center gap-2 px-4 pt-4 pb-3">
          <span className="size-6 animate-pulse rounded-md bg-sidebar-accent" />
          <span className="h-4 w-24 animate-pulse rounded bg-sidebar-accent" />
        </div>
        <div className="mx-2 h-8 animate-pulse rounded-md bg-sidebar-accent/60" />
        <div className="mt-auto flex items-center gap-2 border-t px-4 py-3">
          <UserRound className="size-5 text-muted-foreground" />
        </div>
      </div>
    </>
  );
}
