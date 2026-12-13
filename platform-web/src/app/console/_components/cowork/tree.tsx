"use client";

import {
  Brain,
  ChevronRight,
  Files,
  Globe,
  MoreHorizontal,
  Pin,
  Plus,
  Trash2,
} from "lucide-react";
import { usePathname } from "next/navigation";
import { useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { cn } from "@garam/design/lib/utils";
import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { parseConsolePath } from "../navigation";
import { NewNodeDialog, PinDialog, RenameDialog, TrashDialog } from "./dialogs";
import { useShellCowork } from "./report";
import { TYPE_ICON, coworkHref, type TreeNode } from "./types";

const ROW =
  "group flex h-9 items-center gap-1 rounded-lg pr-1 text-sm hover:bg-accent focus-within:bg-accent data-[current=true]:bg-accent data-[current=true]:font-medium";
const LINK =
  "flex min-w-0 flex-1 items-center gap-2 rounded-md py-1.5 outline-none focus-visible:ring-3 focus-visible:ring-ring/50";
const LABEL =
  "px-3 pt-4 pb-1 text-xs font-medium tracking-wide text-muted-foreground uppercase";

/** What a control of the tree opened, and on which node. */
type Opened =
  | { kind: "new"; node: TreeNode | null }
  | { kind: "rename" | "trash" | "pin"; node: TreeNode };

/**
 * The organization's Cowork in the list column (mockup 14 screens 06
 * and 08): where it is stored, the pins, the tree of drawers opened
 * down to the node on screen, and at the bottom the bots' memory and
 * the trash, above them the documents not yet moved into Cowork. A
 * row's `+` and `⋯` show on hover or focus, and always on the row on
 * screen; nothing that writes shows to a caller who may not.
 */
export function CoworkTree({
  orgName,
  onNavigate,
  documentsHref,
}: {
  orgName: string;
  onNavigate?: () => void;
  /**
   * The Documents section, which the menu no longer lists, until its
   * documents move into Cowork (#2890); absent where it is not shown.
   */
  documentsHref?: string;
}) {
  const t = useTranslator();
  const shell = useShellCowork();
  const location = parseConsolePath(usePathname());
  const [toggled, setToggled] = useState<Record<string, boolean>>({});
  const [opened, setOpened] = useState<Opened | null>(null);
  const back = useRef<HTMLElement | null>(null);
  if (shell === undefined) return null;

  const { org, mayWrite } = shell;
  const currentId = location.kind === "org" ? location.item : undefined;
  const nodes = shell.nodes.filter((node) => !node.path.startsWith("."));
  const current = shell.nodes.find((node) => node.id === currentId);
  const pinned = new Set(shell.pins.map((node) => node.id));
  const trash = shell.nodes.find((node) => node.reserved === "trash");
  const memory = shell.nodes.find((node) => node.reserved === "memory");
  const childrenOf = (path: string) =>
    nodes.filter((node) => node.parent === path);
  // A drawer is open where the caller opened it, and otherwise where
  // the node on screen is inside it.
  const isOpen = (drawer: TreeNode) =>
    toggled[drawer.path] ??
    (current !== undefined && current.path.startsWith(`${drawer.path}/`));
  const open = (next: Opened, from: HTMLElement) => {
    back.current = from;
    setOpened(next);
  };
  const close = (next: boolean) => {
    if (!next) setOpened(null);
  };

  const controls = (node: TreeNode, selected: boolean) =>
    mayWrite && (
      <span
        className={cn(
          "flex items-center opacity-0 group-hover:opacity-100 group-focus-within:opacity-100",
          selected && "opacity-100",
        )}
      >
        {node.type === "drawer" && (
          <Button
            type="button"
            variant="ghost"
            size="icon-xs"
            aria-label={t("cowork.add", { name: node.name })}
            title={t("cowork.add", { name: node.name })}
            onClick={(event) =>
              open({ kind: "new", node }, event.currentTarget)
            }
          >
            <Plus />
          </Button>
        )}
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              aria-label={t("cowork.actions", { name: node.name })}
              onPointerDown={(event) => {
                back.current = event.currentTarget;
              }}
              onKeyDown={(event) => {
                back.current = event.currentTarget;
              }}
            >
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem
              onSelect={() => setOpened({ kind: "rename", node })}
            >
              {t("cowork.rename")}
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => setOpened({ kind: "pin", node })}>
              {pinned.has(node.id) ? t("cowork.unpin") : t("cowork.pin")}
            </DropdownMenuItem>
            <DropdownMenuItem
              variant="destructive"
              onSelect={() => setOpened({ kind: "trash", node })}
            >
              {t("cowork.toTrash")}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </span>
    );

  const row = (node: TreeNode, depth: number): React.ReactNode => {
    const Icon = TYPE_ICON[node.type];
    const selected = node.id === currentId;
    const drawer = node.type === "drawer";
    const expanded = drawer && isOpen(node);
    const children = drawer ? childrenOf(node.path) : [];
    return (
      <li key={node.id}>
        <div
          className={ROW}
          data-current={selected}
          style={{ paddingLeft: `${depth * 1}rem` }}
        >
          {drawer ? (
            <button
              type="button"
              aria-expanded={expanded}
              aria-label={t(expanded ? "cowork.collapse" : "cowork.expand", {
                name: node.name,
              })}
              onClick={() =>
                setToggled((was) => ({ ...was, [node.path]: !expanded }))
              }
              className="flex size-6 shrink-0 items-center justify-center rounded-md text-muted-foreground outline-none hover:bg-background focus-visible:ring-3 focus-visible:ring-ring/50"
            >
              <ChevronRight
                aria-hidden
                className={cn(
                  "size-3.5 transition-transform",
                  expanded && "rotate-90",
                )}
              />
            </button>
          ) : (
            <span aria-hidden className="size-6 shrink-0" />
          )}
          <IntentLink
            href={coworkHref(org, node.id)}
            onClick={onNavigate}
            aria-current={selected ? "page" : undefined}
            className={LINK}
          >
            <Icon
              aria-hidden
              className="size-4 shrink-0 text-muted-foreground"
            />
            <span className="truncate">{node.name}</span>
          </IntentLink>
          {controls(node, selected)}
        </div>
        {expanded && children.length > 0 && (
          <ul className="flex flex-col">
            {children.map((child) => row(child, depth + 1))}
          </ul>
        )}
      </li>
    );
  };

  return (
    <div className="flex flex-1 flex-col px-3 pb-3">
      <p className="flex items-center gap-2 px-3 pt-3 text-xs text-muted-foreground">
        <Globe aria-hidden className="size-3.5" />
        {t("cowork.stored")}
      </p>

      {shell.pins.length > 0 && (
        <section aria-label={t("cowork.pinned")}>
          <h2 className={LABEL}>{t("cowork.pinned")}</h2>
          <ul className="flex flex-col">
            {shell.pins.map((node) => {
              const Icon = TYPE_ICON[node.type];
              return (
                <li key={node.id}>
                  <div
                    className={cn(ROW, "pl-3")}
                    data-current={node.id === currentId}
                  >
                    <IntentLink
                      href={coworkHref(org, node.id)}
                      onClick={onNavigate}
                      aria-current={node.id === currentId ? "page" : undefined}
                      className={LINK}
                    >
                      <Icon
                        aria-hidden
                        className="size-4 shrink-0 text-muted-foreground"
                      />
                      <span className="flex-1 truncate">{node.name}</span>
                      <Pin
                        aria-hidden
                        className="size-3.5 shrink-0 text-muted-foreground"
                      />
                    </IntentLink>
                  </div>
                </li>
              );
            })}
          </ul>
        </section>
      )}

      <section aria-label={orgName}>
        <h2 className={LABEL}>
          <IntentLink
            href={coworkHref(org)}
            onClick={onNavigate}
            aria-current={currentId === undefined ? "page" : undefined}
            className="rounded-sm outline-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:text-foreground"
          >
            {orgName}
          </IntentLink>
        </h2>
        <ul className="flex flex-col">
          {childrenOf("").map((node) => row(node, 0))}
        </ul>
        {mayWrite && (
          <Button
            type="button"
            variant="ghost"
            className="mt-1 w-full justify-start gap-2 pl-3 text-muted-foreground"
            onClick={(event) =>
              open({ kind: "new", node: null }, event.currentTarget)
            }
          >
            <Plus aria-hidden />
            {t("cowork.new")}
          </Button>
        )}
      </section>

      <ul className="mt-auto flex flex-col border-t pt-2">
        {documentsHref && (
          <li>
            <IntentLink
              href={documentsHref}
              onClick={onNavigate}
              className={cn(
                ROW,
                "gap-2 px-3 outline-none focus-visible:ring-3 focus-visible:ring-ring/50",
              )}
            >
              <Files aria-hidden className="size-4 text-muted-foreground" />
              {t("shell.menu.documents")}
            </IntentLink>
          </li>
        )}
        {memory && (
          <li
            className="flex h-9 items-center gap-2 px-3 text-sm"
            title={t("cowork.memoryNote")}
          >
            <Brain aria-hidden className="size-4 text-muted-foreground" />
            <span>{t("cowork.memory")}</span>
            <span className="sr-only">{t("cowork.memoryNote")}</span>
          </li>
        )}
        {trash && (
          <li>
            <IntentLink
              href={coworkHref(org, trash.id)}
              onClick={onNavigate}
              aria-current={trash.id === currentId ? "page" : undefined}
              className={cn(
                ROW,
                "gap-2 px-3 outline-none focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-accent aria-[current=page]:font-medium",
              )}
            >
              <Trash2 aria-hidden className="size-4 text-muted-foreground" />
              {t("cowork.trash")}
            </IntentLink>
          </li>
        )}
      </ul>

      {mayWrite && opened?.kind === "new" && (
        <NewNodeDialog
          key={opened.node?.id ?? ""}
          open
          onOpenChange={close}
          returnFocus={back}
          org={org}
          parent={opened.node?.path ?? ""}
          parentName={opened.node?.name ?? orgName}
          defaultType={opened.node?.defaultType}
        />
      )}
      {mayWrite && opened?.kind === "rename" && (
        <RenameDialog
          key={opened.node.id}
          open
          onOpenChange={close}
          returnFocus={back}
          org={org}
          node={opened.node}
        />
      )}
      {mayWrite && opened?.kind === "pin" && (
        <PinDialog
          key={opened.node.id}
          open
          onOpenChange={close}
          returnFocus={back}
          org={org}
          node={opened.node}
          pinned={pinned.has(opened.node.id)}
        />
      )}
      {mayWrite && opened?.kind === "trash" && (
        <TrashDialog
          key={opened.node.id}
          open
          onOpenChange={close}
          returnFocus={back}
          org={org}
          node={opened.node}
        />
      )}
    </div>
  );
}
