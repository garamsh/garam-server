"use client";

import {
  ChevronLeft,
  ChevronRight,
  Menu,
  Package,
  Plus,
  Receipt,
} from "lucide-react";
import { usePathname, useSearchParams } from "next/navigation";
import { useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetTitle,
  SheetTrigger,
} from "@garam/design/ui/sheet";
import { cn } from "@garam/design/lib/utils";
import { useTranslator } from "@/lib/messages/locale-context";

import { ChatList } from "./chat-list";
import { CoworkTree } from "./cowork/tree";
import { IntentLink } from "./intent-link";
import {
  isUnknownOrg,
  orgHref,
  parseConsolePath,
  type ConsoleOrg,
} from "./navigation";
import type { OrgRole } from "./org-role";
import { useOrgShell } from "./org-shell";
import { useShellFolders } from "./shell-folders";
import {
  SHELL_MENU,
  entryOf,
  itemHref,
  flatItems,
  mayAdminister,
  type ShellEntry,
  type ShellItem,
} from "./shell-menu";

type Props = {
  orgs: readonly ConsoleOrg[] | null;
  /** Called when a link of the column is followed. */
  onNavigate?: () => void;
};

const ROW =
  "flex h-9 items-center gap-3 rounded-lg px-3 text-sm outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-accent-foreground";

/**
 * Whether the caller sees an entry: Admin to administrators alone, and
 * any entry unless the server denies every list it holds. A role that
 * was not read, or not yet, is not an administrator's, so Admin stays
 * out until the role reads `owner` or `admin`.
 */
function visible(
  entry: ShellEntry,
  role: OrgRole | null,
  hidden: ReadonlySet<string>,
): boolean {
  if (entry.adminOnly && !mayAdminister(role)) return false;
  return flatItems(entry.items).some((item) => !hidden.has(item.segment));
}

/** One list item, then the lists one level down under it, indented. */
function ItemRow({
  item,
  org,
  current,
  hidden,
  onNavigate,
  nested = false,
}: {
  item: ShellItem;
  org: string;
  current: string;
  hidden: ReadonlySet<string>;
  onNavigate?: () => void;
  nested?: boolean;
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
          className={cn(ROW, "text-foreground", nested && "pl-8")}
        >
          {t(item.label)}
        </IntentLink>
      )}
      {children.length > 0 && (
        <ul className="mt-1 flex flex-col gap-1">
          {children.map((child) => (
            <ItemRow
              key={child.segment}
              item={child}
              org={org}
              current={current}
              hidden={hidden}
              onNavigate={onNavigate}
              nested
            />
          ))}
        </ul>
      )}
    </li>
  );
}

/**
 * The list column's content (mockup 8, decision 3): the organization's
 * menu on the first screen, and once an entry is opened that entry's
 * list under a "‹ name" row that returns to the menu. The row is as
 * tall as the page's top bar so the underline runs through both.
 */
function StoreColumn({ onNavigate }: { onNavigate?: () => void }) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  if (location.kind !== "store") return null;
  const browsing = location.page === "browse" || location.page === "product";
  return (
    <>
      <div className="flex h-topbar shrink-0 items-center border-b px-4">
        <span className="truncate font-semibold">{t("store.title")}</span>
      </div>
      <ul aria-label={t("store.title")} className="flex flex-col gap-1 p-3">
        <li>
          <IntentLink
            href="/console/store"
            onClick={onNavigate}
            aria-current={browsing ? "page" : undefined}
            className={ROW}
          >
            <Package className="size-[1.125rem] text-muted-foreground" />
            <span className="flex-1">{t("store.browse")}</span>
          </IntentLink>
        </li>
        <li>
          <IntentLink
            href="/console/store/orders"
            onClick={onNavigate}
            aria-current={!browsing ? "page" : undefined}
            className={ROW}
          >
            <Receipt className="size-[1.125rem] text-muted-foreground" />
            <span className="flex-1">{t("store.yourOrders")}</span>
          </IntentLink>
        </li>
      </ul>
    </>
  );
}

/**
 * The organization's document folders under the Documents item (mockup
 * 8 ODocs): each with how many documents it holds, and the documents in
 * no folder. The route reports them; none reported, none drawn.
 */
function DocumentFolders({
  org,
  onNavigate,
}: {
  org: string;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const shell = useShellFolders();
  const open = useSearchParams().get("folder");
  if (shell === undefined) return null;
  const row = (id: string, name: string, count: number) => (
    <li key={id}>
      <IntentLink
        href={`${orgHref(org, "documents")}?folder=${encodeURIComponent(id)}`}
        onClick={onNavigate}
        aria-current={open === id ? "page" : undefined}
        className={cn(ROW, "pl-8 text-foreground")}
      >
        <span className="flex-1 truncate">{name}</span>
        <span className="text-muted-foreground tabular-nums">{count}</span>
      </IntentLink>
    </li>
  );
  return (
    <ul aria-label={t("documents.folders")} className="flex flex-col gap-1">
      {shell.folders.map((folder) =>
        row(folder.id, folder.name, folder.documents),
      )}
      {row("top", t("documents.top"), shell.top)}
    </ul>
  );
}

function ColumnContent(props: Props) {
  const location = parseConsolePath(usePathname());
  if (location.kind === "store") {
    return <StoreColumn onNavigate={props.onNavigate} />;
  }
  return <OrgColumn {...props} />;
}

function OrgColumn({ orgs, onNavigate }: Props) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  const shell = useOrgShell();
  const folder = useSearchParams().get("folder");
  if (location.kind !== "org" || isUnknownOrg(location, orgs)) return null;

  const hidden = new Set(shell?.hidden);
  const role = shell?.role ?? null;
  const entry = entryOf(location.section.segment);
  const name =
    orgs?.find((org) => org.slug === location.org)?.name ?? location.org;

  if (entry === undefined || !visible(entry, role, hidden)) {
    return (
      <>
        <div className="flex h-topbar shrink-0 items-center border-b px-4">
          <span className="truncate font-semibold">{name}</span>
        </div>
        <ul
          aria-label={t("shell.menu")}
          className="flex flex-1 flex-col gap-1 p-3"
        >
          {SHELL_MENU.filter(
            (candidate) =>
              !candidate.unlisted && visible(candidate, role, hidden),
          ).map((candidate) => (
            <li
              key={candidate.id}
              className={cn(candidate.adminOnly && "mt-auto")}
            >
              <IntentLink
                href={orgHref(location.org, candidate.home)}
                onClick={onNavigate}
                className={ROW}
              >
                <candidate.icon className="size-[1.125rem] text-muted-foreground" />
                <span className="flex-1">{t(candidate.label)}</span>
                <ChevronRight
                  aria-hidden
                  className="size-4 text-muted-foreground"
                />
              </IntentLink>
            </li>
          ))}
        </ul>
      </>
    );
  }

  return (
    <>
      <div className="flex h-topbar shrink-0 items-center gap-1 border-b pr-2 pl-2">
        <IntentLink
          href={orgHref(location.org, "")}
          onClick={onNavigate}
          aria-label={t("shell.back", { name: t(entry.label) })}
          className="flex min-w-0 flex-1 items-center gap-1 rounded-lg px-1 py-1.5 outline-none focus-visible:ring-3 focus-visible:ring-ring/50"
        >
          <ChevronLeft aria-hidden className="size-4 text-muted-foreground" />
          <span className="truncate font-semibold">{t(entry.label)}</span>
        </IntentLink>
        {entry.action && !hidden.has(entry.action.segment) && (
          <Button asChild variant="ghost" size="icon">
            <IntentLink
              href={orgHref(location.org, entry.action.segment)}
              onClick={onNavigate}
              aria-label={t(entry.action.label)}
              title={t(entry.action.label)}
            >
              <Plus />
            </IntentLink>
          </Button>
        )}
      </div>
      {entry.id === "chat" ? (
        <div className="p-3">
          <ChatList
            org={location.org}
            chats={shell?.chats}
            onNavigate={onNavigate}
          />
        </div>
      ) : entry.id === "cowork" ? (
        <CoworkTree
          orgName={name}
          onNavigate={onNavigate}
          documentsHref={
            hidden.has("documents")
              ? undefined
              : orgHref(location.org, "documents")
          }
        />
      ) : (
        <ul aria-label={t(entry.label)} className="flex flex-col gap-1 p-3">
          {entry.items.map((item) => (
            <ItemRow
              key={item.segment}
              item={item}
              org={location.org}
              // A folder open is the folder's row's to mark, not Documents'.
              current={
                entry.id === "documents" && folder
                  ? ""
                  : location.section.segment
              }
              hidden={hidden}
              onNavigate={onNavigate}
            />
          ))}
          {entry.id === "documents" && (
            <li>
              <DocumentFolders org={location.org} onNavigate={onNavigate} />
            </li>
          )}
        </ul>
      )}
    </>
  );
}

/** The list column beside the rail; an organization's pages only. */
export function ShellList(props: Props) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  if (
    location.kind !== "store" &&
    (location.kind !== "org" || isUnknownOrg(location, props.orgs))
  ) {
    return null;
  }
  return (
    <aside
      aria-label={t("shell.menu")}
      className="sticky top-0 hidden h-svh w-64 shrink-0 flex-col overflow-y-auto border-r bg-sidebar md:flex"
    >
      <ColumnContent {...props} />
    </aside>
  );
}

/**
 * The same column in a sheet, for the widths that have no room beside
 * the page. Its button sits in the rail, which is on screen at every
 * width.
 */
export function ShellListSheet(props: Props) {
  const [open, setOpen] = useState(false);
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  if (
    location.kind !== "store" &&
    (location.kind !== "org" || isUnknownOrg(location, props.orgs))
  ) {
    return null;
  }
  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="size-9 md:hidden"
          aria-label={t("shell.menu")}
        >
          <Menu />
        </Button>
      </SheetTrigger>
      <SheetContent side="left" className="w-64 gap-0 p-0">
        <SheetTitle className="sr-only">{t("shell.menu")}</SheetTitle>
        <SheetDescription className="sr-only">
          {t("shell.menu")}
        </SheetDescription>
        <ColumnContent {...props} onNavigate={() => setOpen(false)} />
      </SheetContent>
    </Sheet>
  );
}
