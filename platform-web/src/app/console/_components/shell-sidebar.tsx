"use client";

import {
  Check,
  ChevronRight,
  ChevronsUpDown,
  Menu,
  Package,
  Plus,
  Receipt,
  Search,
  Store,
  UserRound,
} from "lucide-react";
import { usePathname } from "next/navigation";
import {
  Fragment,
  useEffect,
  useId,
  useRef,
  useState,
  useSyncExternalStore,
} from "react";

import { cn } from "@garam/design/lib/utils";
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
  SheetContent,
  SheetDescription,
  SheetTitle,
  SheetTrigger,
} from "@garam/design/ui/sheet";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatList } from "./chat-list";
import { UnreadBadge } from "./chat-rows";
import { OPEN_PALETTE, openPalette } from "./command-palette";
import { CoworkTree } from "./cowork/tree";
import { useShellCowork } from "./cowork/report";
import { IntentLink } from "./intent-link";
import {
  isUnknownOrg,
  orgHref,
  parseConsolePath,
  type ConsoleOrg,
} from "./navigation";
import type { OrgRole } from "./org-role";
import { useOrgShell } from "./org-shell";
import { OrgTile } from "./org-tile";
import { PresenceBeat } from "./presence-beat";
import {
  SHELL_MENU,
  entryOf,
  flatItems,
  itemHref,
  mayAdminister,
  type ShellEntry,
  type ShellItem,
} from "./shell-menu";
import { AppSettingsMenu, UserMenu } from "./user-menu";

type Props = {
  orgs: readonly ConsoleOrg[] | null;
  nickname: string | null;
};

/** Called when a link of the sidebar is followed, to close its sheet. */
type Navigate = { onNavigate?: () => void };

/**
 * One row of the sidebar. The page on screen is marked by the one row
 * that leads to it (`aria-current`), in the accent colour.
 */
const ROW =
  "flex h-8 min-w-0 items-center gap-2.5 rounded-md px-2 text-sm text-sidebar-foreground outline-none transition-colors duration-150 hover:bg-sidebar-accent active:bg-sidebar-accent/70 focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-medium aria-[current=page]:text-sidebar-accent-foreground has-data-[pending=true]:bg-sidebar-accent has-data-[pending=true]:font-medium has-data-[pending=true]:text-sidebar-accent-foreground";

const ICON = "size-4 shrink-0 text-muted-foreground";

/** "⌘" on a Mac and "Ctrl" elsewhere, read once the page runs. */
function useModifier(): string {
  return useSyncExternalStore(
    () => () => {},
    () => (/Mac|iPhone|iPad/u.test(navigator.platform) ? "⌘" : "Ctrl"),
    () => "Ctrl",
  );
}

/**
 * Whether the caller sees an entry: Admin to administrators alone, and
 * any entry unless the server denies every list it holds. A role that
 * was not read, or not yet, is not an administrator's.
 */
function visible(
  entry: ShellEntry,
  role: OrgRole | null,
  hidden: ReadonlySet<string>,
): boolean {
  if (entry.adminOnly && !mayAdminister(role)) return false;
  return flatItems(entry.items).some((item) => !hidden.has(item.segment));
}

/**
 * The organization on screen and the way to another (ADR-0355): its
 * tile and name open the list of the caller's organizations, and `+`
 * joins or creates one.
 */
function OrgSwitcher({ orgs, onNavigate }: Props & Navigate) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  const active = location.kind === "org" ? location.org : null;
  const current = orgs?.find((org) => org.slug === active);
  const name =
    location.kind === "store"
      ? t("store.title")
      : (current?.name ?? active ?? t("shell.spaces"));

  return (
    <div className="flex items-center gap-1 px-2 pt-3 pb-2">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={t("shell.switchOrg", { name })}
            className="flex h-9 min-w-0 flex-1 items-center gap-2 rounded-md px-2 text-left outline-none transition-colors duration-150 hover:bg-sidebar-accent focus-visible:ring-3 focus-visible:ring-ring/50 data-[state=open]:bg-sidebar-accent"
          >
            {location.kind === "store" ? (
              <span className="flex size-6 items-center justify-center rounded-md bg-sidebar-primary text-sidebar-primary-foreground">
                <Store aria-hidden className="size-3.5" />
              </span>
            ) : (
              <OrgTile name={current?.name ?? active ?? undefined} size="md" />
            )}
            <span className="min-w-0 flex-1 truncate font-semibold">
              {name}
            </span>
            <ChevronsUpDown
              aria-hidden
              className="size-4 text-muted-foreground"
            />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-60">
          {orgs?.map((org) => (
            <DropdownMenuItem key={org.slug} asChild>
              <IntentLink
                href={`/console/orgs/${org.slug}`}
                onClick={onNavigate}
                // The organization, not the page: the menu's row marks
                // the page, and only it.
                aria-current={org.slug === active ? "true" : undefined}
              >
                <OrgTile
                  name={org.name}
                  size="sm"
                  current={org.slug === active}
                />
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
      <Button asChild variant="ghost" size="icon-sm">
        <IntentLink
          href="/console/orgs"
          onClick={onNavigate}
          aria-label={t("shell.addOrg")}
          title={t("shell.addOrg")}
        >
          <Plus />
        </IntentLink>
      </Button>
    </div>
  );
}

/** The search field that opens the command palette, its shortcut shown. */
function SearchButton() {
  const t = useTranslator();
  const modifier = useModifier();
  return (
    <div className="px-2 pb-2">
      <button
        type="button"
        onClick={openPalette}
        className="flex h-8 w-full items-center gap-2 rounded-md border bg-background px-2 text-sm text-muted-foreground shadow-xs outline-none transition-colors duration-150 hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
      >
        <Search aria-hidden className="size-4" />
        <span className="flex-1 text-left">{t("shell.search")}</span>
        <kbd className="hidden rounded border bg-muted px-1.5 font-sans text-[0.6875rem] leading-5 md:inline">
          {modifier} K
        </kbd>
      </button>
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
        <p className="px-3 pt-3 pb-1 text-xs font-medium text-muted-foreground">
          {t(item.group)}
        </p>
      )}
      {!hidden.has(item.segment) && (
        <IntentLink
          href={itemHref(org, item)}
          onClick={onNavigate}
          aria-current={current === item.segment ? "page" : undefined}
          className={cn(ROW, "text-sidebar-foreground/90")}
          style={{ paddingLeft: `${2.25 + depth * 0.75}rem` }}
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
function useSublist(entry: ShellEntry, hidden: ReadonlySet<string>) {
  const cowork = useShellCowork();
  if (entry.id === "chat") return "chat" as const;
  // Cowork's tree is the Cowork route's to read; elsewhere Cowork is
  // one page.
  if (entry.id === "cowork") return cowork ? ("cowork" as const) : null;
  const rest = entry.items.filter(
    (item) => item.segment !== entry.home && !hidden.has(item.segment),
  );
  const own = entry.items.find((item) => item.segment === entry.home);
  // An entry whose one list is its own page holds nothing further.
  if (rest.length === 0 && !own?.children?.length) return null;
  return entry.items;
}

function EntryNode({
  entry,
  org,
  orgName,
  segment,
  hidden,
  toggled,
  onToggle,
  onNavigate,
}: {
  entry: ShellEntry;
  org: string;
  orgName: string;
  segment: string;
  hidden: ReadonlySet<string>;
  toggled: boolean | undefined;
  onToggle: (open: boolean) => void;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const shell = useOrgShell();
  const id = useId();
  const sublist = useSublist(entry, hidden);
  const inside =
    entry.home === "" ? segment === "" : entryOf(segment)?.id === entry.id;
  // The entry that holds the page on screen is always unfolded, so the
  // page's row is always in view; any other one as the caller left it.
  const open =
    sublist !== null && (inside || entry.expanded === true || toggled === true);
  const label = t(entry.label);

  return (
    <li>
      <div className="group/row relative">
        <IntentLink
          href={orgHref(org, entry.home)}
          onClick={onNavigate}
          aria-current={
            inside && (sublist === null || segment === entry.home)
              ? "page"
              : undefined
          }
          className={cn(ROW, sublist !== null && "pr-8")}
        >
          <entry.icon aria-hidden className={ICON} />
          <span className="flex-1 truncate">{label}</span>
          {entry.id === "chat" && (
            // The count over every conversation, not the first page's.
            <UnreadBadge count={shell?.chats?.unread ?? 0} />
          )}
        </IntentLink>
        {sublist !== null && inside && !entry.expanded && (
          <ChevronRight
            aria-hidden
            className="pointer-events-none absolute top-2 right-2 size-4 rotate-90 text-muted-foreground"
          />
        )}
        {sublist !== null && !inside && !entry.expanded && (
          <button
            type="button"
            aria-expanded={open}
            aria-controls={open ? id : undefined}
            aria-label={t(open ? "shell.collapse" : "shell.expand", {
              name: label,
            })}
            onClick={() => onToggle(!open)}
            className={cn(
              "absolute top-1 right-1 flex size-6 items-center justify-center rounded text-muted-foreground outline-none transition-opacity duration-150 hover:bg-sidebar-accent hover:text-foreground focus-visible:opacity-100 focus-visible:ring-3 focus-visible:ring-ring/50 group-hover/row:opacity-100",
              open ? "opacity-100" : "opacity-0",
            )}
          >
            <ChevronRight
              aria-hidden
              className={cn(
                "size-4 transition-transform duration-200 ease-out",
                open && "rotate-90",
              )}
            />
          </button>
        )}
      </div>
      {open && (
        <div
          id={id}
          className="animate-in duration-200 ease-out fade-in-0 slide-in-from-top-1 motion-reduce:animate-none"
        >
          <div>
            {sublist === "chat" ? (
              <div className="flex flex-col gap-px py-0.5 pl-4">
                {entry.action &&
                  !hidden.has(entry.action.segment) &&
                  shell?.chats?.bots !== false && (
                    <IntentLink
                      href={orgHref(org, entry.action.segment)}
                      onClick={onNavigate}
                      className={cn(ROW, "text-muted-foreground")}
                    >
                      <Plus aria-hidden className="size-4" />
                      {t(entry.action.label)}
                    </IntentLink>
                  )}
                <ChatList
                  org={org}
                  chats={shell?.chats}
                  onNavigate={onNavigate}
                />
              </div>
            ) : sublist === "cowork" ? (
              <div className="py-0.5 pl-4">
                <CoworkTree orgName={orgName} onNavigate={onNavigate} />
              </div>
            ) : (
              <ul aria-label={label} className="flex flex-col gap-px py-0.5">
                {sublist
                  .flatMap((item) =>
                    // The entry's own row leads to its first page; what
                    // that page holds is listed under it.
                    item.segment === entry.home
                      ? (item.children ?? [])
                      : [item],
                  )
                  .filter((item) => item.under === undefined)
                  .map((item) => (
                    <ItemRow
                      key={item.segment}
                      item={item}
                      org={org}
                      current={
                        entry.items.find((own) => own.segment === segment)
                          ?.under ?? segment
                      }
                      hidden={hidden}
                      depth={0}
                      onNavigate={onNavigate}
                    />
                  ))}
              </ul>
            )}
          </div>
        </div>
      )}
    </li>
  );
}

/**
 * An organization's menu as one tree (ADR-0355): each entry opens its
 * page, and one with lists under it unfolds them in place, open where
 * the page on screen is inside it and wherever the caller unfolded it.
 */
function OrgMenu({ orgs, onNavigate }: Props & Navigate) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  const shell = useOrgShell();
  // What the caller unfolded, per organization: another organization's
  // menu opens as its own pages leave it.
  const [toggled, setToggled] = useState<
    Record<string, Record<string, boolean>>
  >({});
  if (location.kind !== "org" || isUnknownOrg(location, orgs)) return null;

  const hidden = new Set(shell?.hidden);
  const role = shell?.role ?? null;
  const orgName =
    orgs?.find((org) => org.slug === location.org)?.name ?? location.org;
  const entries = SHELL_MENU.filter((entry) => visible(entry, role, hidden));

  return (
    <ul aria-label={t("shell.menu")} className="flex flex-col gap-px">
      {entries.map((entry) => (
        <Fragment key={entry.id}>
          {entry.apart && <li aria-hidden className="mx-2 my-2 border-t" />}
          <EntryNode
            entry={entry}
            org={location.org}
            orgName={orgName}
            segment={location.section.segment}
            hidden={hidden}
            toggled={toggled[location.org]?.[entry.id]}
            onToggle={(open) =>
              setToggled((was) => ({
                ...was,
                [location.org]: { ...was[location.org], [entry.id]: open },
              }))
            }
            onNavigate={onNavigate}
          />
        </Fragment>
      ))}
    </ul>
  );
}

/** The store's two lists, where the store is on screen. */
function StoreMenu({ onNavigate }: Navigate) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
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
  const location = parseConsolePath(usePathname());
  return (
    <div className="flex items-center gap-1 border-t px-2 py-2">
      <div className="relative min-w-0 flex-1">
        <UserMenu nickname={nickname} withName />
        {location.kind === "org" && <PresenceBeat org={location.org} />}
      </div>
      <TooltipProvider>
        <Tooltip>
          <TooltipTrigger asChild>
            <Button asChild variant="ghost" size="icon-sm">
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
        <OrgMenu {...props} />
        <StoreMenu onNavigate={props.onNavigate} />
      </nav>
      <Foot {...props} />
    </div>
  );
}

/**
 * The console's one sidebar (ADR-0355): the organization and the way
 * to another at its top, search, the organization's menu as a tree, and
 * the account, the store and the app's settings at its foot. It stands
 * beside the page from 768 pixels up; below that the top bar opens it
 * as a sheet.
 */
export function ShellSidebar(props: Props) {
  const t = useTranslator();
  return (
    <aside
      aria-label={t("shell.sidebar")}
      className="sticky top-0 hidden h-svh w-60 shrink-0 flex-col border-r bg-sidebar md:flex"
    >
      <SidebarContent {...props} />
    </aside>
  );
}

/** The bar that holds the sidebar's sheet where there is no room for it. */
export function ShellTopBar(props: Props) {
  const t = useTranslator();
  const [open, setOpen] = useState(false);
  // Closed for the palette: focus goes to the palette, not back to the
  // sheet's button.
  const toPalette = useRef(false);
  const location = parseConsolePath(usePathname());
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
  const name =
    location.kind === "org"
      ? (props.orgs?.find((org) => org.slug === location.org)?.name ??
        location.org)
      : location.kind === "store"
        ? t("store.title")
        : "garam";
  return (
    <div className="sticky top-0 z-30 flex h-12 items-center gap-2 border-b bg-background/95 px-2 backdrop-blur md:hidden">
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={t("shell.sidebar")}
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
          className="w-72 gap-0 bg-sidebar p-0"
        >
          <SheetTitle className="sr-only">{t("shell.sidebar")}</SheetTitle>
          <SheetDescription className="sr-only">
            {t("shell.sidebar")}
          </SheetDescription>
          <SidebarContent {...props} onNavigate={() => setOpen(false)} />
        </SheetContent>
      </Sheet>
      <span className="truncate font-semibold">{name}</span>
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
        className="sticky top-0 hidden h-svh w-60 shrink-0 flex-col border-r bg-sidebar md:flex"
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
