"use client";

import { cn } from "@garam/design/lib/class-names";
import { Menu, Package, Plus, Receipt, UserRound } from "lucide-react";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useMemo, useRef, useState } from "react";

import { MenuColumn, useMenuWidth } from "@garam/design/menu/column.tsx";
import { type MenuEnv, MenuProvider } from "@garam/design/menu/env.tsx";
import { MENU_WIDTH } from "@garam/design/menu/width.ts";
import {
  type MenuRow,
  SettingsRow,
  SpaceMenu,
} from "@garam/design/menu/space-menu.tsx";
import type { Word } from "@garam/design/menu/words.ts";
import {
  type OrganizationKey,
  SECTION_WORDS,
  type SettingsKey,
  ofOrganization,
} from "@garam/design/settings/sections.ts";
import { Button } from "@garam/design/ui/button";
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetTitle,
  SheetTrigger,
} from "@garam/design/ui/sheet";
import { useLast } from "@/hooks/use-last";
import { useServedMenuWidth } from "@/lib/menu-width";
import type { MessageKey } from "@/lib/messages";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatList } from "./chat-list";
import { ConsoleMenu } from "./console-menu";
import { ConsoleRow } from "./console-row";
import { useYoursCount } from "./tasks/yours-badge";
import {
  OPEN_PALETTE,
  openCoworkPalette,
  openPalette,
} from "./command-palette";
import { OPEN_SIDEBAR } from "./tasks/open-menu";
import { CoworkEntered, useCameFrom } from "./cowork/entered";
import { CoworkRowMore } from "./cowork/row-actions";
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
import { PresenceBeat } from "./presence-beat";
import { useSettingsMenu } from "./settings/menu";
import { consoleScreens, settingsHref, settingsKeyOf } from "./settings/nav";
import {
  MY_MENU,
  ORG_MENU,
  entryOf,
  itemHref,
  menuItems,
  type ShellEntry,
  type ShellItem,
} from "./shell-menu";
import { UserMenu } from "./user-menu";

type Props = {
  orgs: readonly ConsoleOrg[] | null;
  nickname: string | null;
  /** "" where the person has no photo; null where garam did not say. */
  photo?: string | null;
  /** The organization a screen of none shows the menu of. */
  chosen?: string | null;
};

/** What the sidebar says above Settings, until it is closed. */
type Notice = { notice?: React.ReactNode };

/** Called when a link of the sidebar is followed, to close its sheet. */
type Navigate = { onNavigate?: () => void };

/**
 * One row of the sidebar. The page on screen is marked by the one row
 * that leads to it (`aria-current`), in the accent colour.
 */
const ROW =
  "flex h-8.5 max-md:h-11 min-w-0 items-center gap-2.5 rounded-md px-2.5 text-sm text-sidebar-foreground outline-none transition-colors duration-150 hover:bg-sidebar-accent active:bg-sidebar-accent/70 focus-visible:ring-2 focus-visible:ring-sidebar-ring aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-medium aria-[current=page]:text-sidebar-accent-foreground has-data-[pending=true]:bg-sidebar-accent has-data-[pending=true]:font-medium has-data-[pending=true]:text-sidebar-accent-foreground";

const ICON = "size-4 shrink-0 text-muted-foreground";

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
function sublistOf(entry: ShellEntry, shown: readonly ShellItem[]) {
  if (entry.id === "chat") return "chat" as const;
  // Cowork is entered: its menu takes the column's place.
  if (entry.id === "cowork") return null;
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
  "skills",
  "settings",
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

/**
 * The menu's rows (ADR-0355, ADR-0399): the person's own entries and the
 * chosen organization's, each opening its page, and the one the page on
 * screen is inside unfolded in place, and no other. A caller in no
 * organization has the person's own alone.
 */
function useRows(org: string | null, onNavigate?: () => void) {
  const t = useTranslator();
  const location = useConsoleLocation();
  const shell = useOrgShell(org);
  const chats = useMyChats(org);
  const yours = useYoursCount();
  const openChat = useSearchParams().get("with");
  const hidden = new Set(shell?.hidden);
  const segment = location.kind === "org" ? location.section.segment : null;
  // A row drawn before what the page reports would move or change where
  // it leads under the pointer, so it is not drawn until the report is
  // in: the organization's rows, whose addresses follow the role, and
  // those under Chat's list while that list is unfolded and unread.
  const reported = org !== null && REPORTING.has(location.kind);
  const waiting = reported && shell === undefined;
  const listing =
    reported &&
    chats === undefined &&
    location.kind === "org" &&
    entryOf(location.section.segment)?.id === "chat";

  const row = (entry: ShellEntry): MenuRow => {
    const shown = menuItems(entry, hidden);
    const sublist = sublistOf(entry, shown);
    // The entry that holds the page on screen is the one unfolded.
    const open =
      segment === null
        ? location.kind === entry.id
        : entryOf(segment)?.id === entry.id;
    const unfolded = open && sublist !== null && org !== null;
    const label = t(entry.label);
    // What starts a chat stands on Chat's row on every screen.
    const add =
      sublist === "chat" &&
      entry.action &&
      !hidden.has(entry.action.segment) &&
      shell?.chats?.bots !== false
        ? entry.action
        : undefined;
    return {
      key: entry.id,
      href: entryHref(entry, org, shown),
      // Entering Cowork keeps the sheet open over its menu.
      onSelect: entry.id === "cowork" && org !== null ? undefined : onNavigate,
      here: open,
      // A chat on screen is marked on its own row under Chat.
      current:
        open &&
        (sublist === null ||
          segment === null ||
          segment === homeOf(entry, shown)) &&
        !(sublist === "chat" && openChat !== null),
      nests: org !== null && sublist !== null,
      held: listing && entry.id !== "chat",
      // The count over every conversation, not the first page's;
      // unfolded, each chat carries its own.
      unread:
        entry.id === "chat" && shell?.chats?.unread
          ? t("chat.unread", { count: shell.chats.unread })
          : undefined,
      count:
        entry.id === "inbox" && yours
          ? {
              text: String(yours),
              label: t("tasks.yoursCount", { count: yours }),
            }
          : undefined,
      action:
        add && org !== null
          ? {
              buttons: 1,
              content: (
                <IntentLink
                  // Over the chat that is open, where leaving the dialog
                  // goes back to it.
                  href={
                    openChat !== null
                      ? `${chatHref(org, openChat)}&new=1`
                      : orgHref(org, add.segment)
                  }
                  onClick={onNavigate}
                  aria-label={t(add.label)}
                  title={t(add.label)}
                  className="flex size-6 items-center justify-center rounded text-muted-foreground outline-none hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring max-md:size-11"
                >
                  <Plus aria-hidden className="size-4" />
                </IntentLink>
              ),
            }
          : entry.id === "cowork" && org !== null
            ? {
                buttons: 1,
                quiet: true,
                content: <CoworkRowMore org={org} onNavigate={onNavigate} />,
              }
            : undefined,
      list: unfolded
        ? {
            out: true,
            content: (
              <div
                className={cn(
                  "animate-in pt-0.5 pb-1.5 duration-200 ease-out fade-in-0 slide-in-from-top-1 motion-reduce:animate-none",
                  // A chat row brings its own indent.
                  sublist !== "chat" && "pl-4.5",
                )}
              >
                {sublist === "chat" ? (
                  <ChatList
                    org={org}
                    me={shell?.user?.grn ?? null}
                    chats={chats}
                    onNavigate={onNavigate}
                  />
                ) : (
                  <ul aria-label={label} className="flex flex-col gap-px">
                    {sublist
                      // The entry's own row leads to its first page.
                      .slice(1)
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
            ),
          }
        : undefined,
    };
  };

  // Kept where the server denies no list it holds.
  const rows = (entries: readonly ShellEntry[]) =>
    entries
      .filter(
        (entry) =>
          entry.items.length === 0 || menuItems(entry, hidden).length > 0,
      )
      .map(row);

  return {
    mine: rows(MY_MENU),
    organization: org === null ? [] : rows(ORG_MENU),
    waiting,
  };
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

/** The web's own words for the menu's. */
const WORDS: Record<Word, MessageKey> = {
  "menu.chat": "shell.menu.chat",
  "menu.cowork": "shell.menu.cowork",
  "menu.documents": "shell.menu.documents",
  "menu.inbox": "shell.menu.inbox",
  "menu.mybots": "shell.menu.mybots",
  "menu.skills": "skills.title",
  "menu.teams": "shell.menu.teams",
  "shell.back": "shell.back",
  "shell.joinOrg": "shell.addOrg",
  "shell.menu": "shell.main",
  "shell.mine": "shell.group.mine",
  "shell.newOrg": "shell.newOrg",
  "shell.organization": "shell.group.org",
  "shell.resizeMenu": "shell.resizeMenu",
  "shell.search": "shell.search",
  "shell.switchOrg": "shell.switchOrg",
};

/** What the menu shared with the desktop asks of the console. */
function useMenuEnv(): MenuEnv {
  const t = useTranslator();
  return useMemo<MenuEnv>(
    () => ({
      t: (word, values) => t(WORDS[word], values),
      link: IntentLink,
    }),
    [t],
  );
}

/**
 * The person's role in `org`: what its page reported, else what the
 * list of their organizations says, so the menu is right before that.
 */
function roleIn(
  reported: OrgRole | null | undefined,
  orgs: readonly ConsoleOrg[] | null,
  org: string | null,
): OrgRole | null {
  return reported ?? orgs?.find((one) => one.slug === org)?.role ?? null;
}

/**
 * The console's screen on show, which takes the console's menu: one of
 * the organization's, for whoever manages it. A member's products and
 * the pages they open there keep the settings' menu.
 */
function consoleShown(
  screen: SettingsKey | undefined,
  role: OrgRole | null,
  org: string | null,
): OrganizationKey | undefined {
  if (screen === undefined || org === null || !ofOrganization(screen)) {
    return undefined;
  }
  return consoleScreens(role, new Set()).length > 0 ? screen : undefined;
}

/** The menu the desktop draws too, with what the console reads. */
function SidebarContent({
  orgs,
  nickname,
  photo,
  chosen = null,
  notice,
  onNavigate,
}: Props & Navigate & Notice) {
  const t = useTranslator();
  const location = useConsoleLocation();
  const active = useMenuOrg(chosen);
  const org = isUnknownOrg(location, orgs) ? null : active;
  const { mine, organization, waiting } = useRows(org, onNavigate);
  const cowork =
    org !== null &&
    location.kind === "org" &&
    location.org === org &&
    location.section.segment === "cowork";
  const screen =
    location.kind !== "org" || location.org === org
      ? settingsKeyOf(location)
      : undefined;
  const shell = useOrgShell(org);
  const role = roleIn(shell?.role, orgs, org);
  const managed =
    org === null ? [] : consoleScreens(role, new Set(shell?.hidden));
  const consoleScreen = consoleShown(screen, role, org);
  // The menus that are entered lead back to the last page outside them.
  const cameFrom = useCameFrom(cowork || screen !== undefined, org ?? "");
  const home = org === null ? "/console/orgs" : orgHref(org, "");
  const settings = useSettingsMenu({
    org,
    role,
    current: screen,
    back: cameFrom ?? home,
    onNavigate,
  });
  const router = useRouter();
  const env = useMenuEnv();
  const account = (
    <>
      <UserMenu nickname={nickname} photo={photo || undefined} withName />
      {location.kind === "org" && <PresenceBeat org={location.org} />}
    </>
  );
  if (consoleScreen && org !== null) {
    return (
      <ConsoleMenu
        org={org}
        orgs={orgs ?? []}
        current={consoleScreen}
        screens={managed}
        reading={shell === undefined}
        back={cameFrom ?? home}
        account={account}
        onNavigate={onNavigate}
      />
    );
  }
  return (
    <div className="flex h-full min-h-0 flex-col">
      <MenuProvider env={env}>
        <SpaceMenu
          org={
            active === null
              ? undefined
              : {
                  id: active,
                  name:
                    orgs?.find((one) => one.slug === active)?.name ?? active,
                }
          }
          orgs={(orgs ?? []).map((one) => ({
            id: one.slug,
            name: one.name,
            href: `/console/orgs/${one.slug}`,
            onSelect: () => {
              rememberChosen(one.slug);
              onNavigate?.();
            },
          }))}
          join={{ href: "/console/orgs", onSelect: onNavigate }}
          search={openPalette}
          inside={
            settings?.inside ??
            (cowork
              ? {
                  title: t("shell.menu.cowork"),
                  back: { href: cameFrom ?? orgHref(org, "") },
                  find: { label: t("cowork.find"), run: openCoworkPalette },
                  content: <CoworkEntered org={org} onNavigate={onNavigate} />,
                }
              : undefined)
          }
          mine={mine}
          organization={organization}
          organizationHeld={waiting}
          after={<StoreMenu onNavigate={onNavigate} />}
          account={account}
          settings={
            <>
              {notice}
              {screen === undefined && org !== null && managed.length > 0 && (
                <ConsoleRow
                  href={settingsHref(managed[0], org)}
                  onNavigate={onNavigate}
                />
              )}
              {screen === undefined && (
                <SettingsRow
                  label={t("shell.settings")}
                  onClick={() => {
                    onNavigate?.();
                    router.push(settingsHref("profile", org));
                  }}
                />
              )}
            </>
          }
        />
      </MenuProvider>
      {settings?.find}
    </div>
  );
}

/** What the shell read, each part as it was last where a redraw missed it. */
function useKept({ orgs, nickname, photo, chosen }: Props): Props {
  return {
    orgs: useLast(orgs),
    nickname: useLast(nickname),
    photo: useLast(photo ?? null),
    chosen: useLast(chosen),
  };
}

/**
 * The console's one sidebar (ADR-0355): the organization and the way
 * to another at its top, search, the organization's menu as a tree, and
 * the account and the app's settings at its foot. It stands
 * beside the page from 768 pixels up; below that the top bar opens it
 * as a sheet.
 */
export function ShellSidebar({ notice, ...read }: Props & Notice) {
  const props = useKept(read);
  const t = useTranslator();
  const env = useMenuEnv();
  const served = useServedMenuWidth();
  return (
    <MenuProvider env={env}>
      <MenuColumn
        served={served}
        label={t("shell.sidebar")}
        className="sticky top-0 hidden h-svh md:flex"
      >
        <SidebarContent {...props} notice={notice} />
      </MenuColumn>
    </MenuProvider>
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
  // The button of a page's own bar that asked for the sheet, which
  // takes the focus back.
  const asker = useRef<HTMLElement | null>(null);
  useEffect(() => {
    function onAsk() {
      asker.current = document.activeElement as HTMLElement | null;
      setOpen(true);
    }
    window.addEventListener(OPEN_SIDEBAR, onAsk);
    return () => window.removeEventListener(OPEN_SIDEBAR, onAsk);
  }, []);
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
        : location.kind === "skills"
          ? t("skills.title")
          : location.kind === "org" && location.section.segment === "mail"
            ? t("shell.menu.inbox")
            : null;
  const screen = settingsKeyOf(location);
  const consoleScreen = consoleShown(
    screen,
    roleIn(shell?.role, props.orgs, menuOrg),
    menuOrg,
  );
  const name = screen
    ? t(consoleScreen ? SECTION_WORDS[consoleScreen] : "prefs.title")
    : chatOf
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
    <div className="sticky top-0 z-30 flex h-12 shrink-0 items-center gap-2 border-b bg-background/95 px-2 backdrop-blur group-has-[[data-own-bar]]/console:hidden group-has-[[data-thread]]/console:hidden md:hidden">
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
        {/* The sheet closes from outside it and on Escape; a close button
            of its own would sit over the organization's name. */}
        <SheetContent
          side="left"
          showCloseButton={false}
          // A menu that was entered opens on its way back.
          onOpenAutoFocus={(event) => {
            const sheet = event.currentTarget as HTMLElement;
            const back = sheet.querySelector<HTMLElement>("[data-back]");
            if (!back) return;
            event.preventDefault();
            back.focus();
          }}
          onCloseAutoFocus={(event) => {
            const from = asker.current;
            asker.current = null;
            if (!toPalette.current && from?.isConnected) {
              event.preventDefault();
              from.focus();
              return;
            }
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
  const width = useMenuWidth(useServedMenuWidth());
  return (
    <>
      <div
        aria-hidden
        className="sticky top-0 h-12 shrink-0 border-b bg-background md:hidden"
      />
      <div
        aria-hidden
        style={{ width, maxWidth: `max(${MENU_WIDTH.least}px, 50vw)` }}
        className="sticky top-0 hidden h-svh shrink-0 flex-col border-r bg-sidebar md:flex"
      >
        <div className="flex h-12.5 items-center gap-2 px-4 pt-2.5">
          <span className="size-6.5 animate-pulse rounded-md bg-sidebar-accent" />
          <span className="h-4 w-24 animate-pulse rounded bg-sidebar-accent" />
        </div>
        <div className="mx-2 mt-2 h-8.5 animate-pulse rounded-md bg-sidebar-accent/60" />
        <div className="mx-4.5 mt-auto mb-1.5 flex h-8.5 items-center">
          <span className="h-4 w-14 animate-pulse rounded bg-sidebar-accent" />
        </div>
        <div className="flex items-center gap-2 border-t px-4 py-3">
          <UserRound className="size-5 text-muted-foreground" />
        </div>
      </div>
    </>
  );
}
