"use client";

import { MoreHorizontal, Plus } from "lucide-react";
import { useRouter } from "next/navigation";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import { useNewPage } from "./new-page";
import { useShellCowork, type ShellCowork } from "./report";

const ACTION =
  "flex size-6 items-center justify-center rounded text-muted-foreground outline-none hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring max-md:size-11";

/**
 * A new page, and the way to Cowork's home, the bots' memory and the
 * trash, on the sidebar's unfolded Cowork row (ADR-0390).
 */
export function CoworkRowActions({ onNavigate }: { onNavigate?: () => void }) {
  const shell = useShellCowork();
  if (shell === undefined) return null;
  return <Actions shell={shell} onNavigate={onNavigate} />;
}

function Actions({
  shell,
  onNavigate,
}: {
  shell: ShellCowork;
  onNavigate?: () => void;
}) {
  const { org } = shell;
  const t = useTranslator();
  const router = useRouter();
  const go = (href: string) => {
    onNavigate?.();
    router.push(href);
  };
  const create = useNewPage(org, shell, go);
  return (
    <>
      {shell.mayWrite && (
        <button
          type="button"
          onClick={() => void create()}
          aria-label={t("cowork.w.newPage")}
          title={t("cowork.w.newPage")}
          className={ACTION}
        >
          <Plus aria-hidden className="size-4" />
        </button>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t("cowork.w.rowMore")}
          title={t("cowork.w.rowMore")}
          className={ACTION}
          data-more
        >
          <MoreHorizontal aria-hidden className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          {/* The row's right click opens this menu in place of the
              browser's, so it offers what that one did for a link. */}
          <DropdownMenuItem asChild>
            <a href={coworkHref(org)} target="_blank" rel="noopener">
              {t("shell.openNewTab")}
            </a>
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => go(coworkHref(org))}>
            {t("cowork.w.home")}
          </DropdownMenuItem>
          {shell.drawers && shell.mayWrite && (
            <DropdownMenuItem onSelect={() => void create(true)}>
              {t("cowork.w.newDrawer")}
            </DropdownMenuItem>
          )}
          {shell.memory && (
            <DropdownMenuItem
              onSelect={() => go(coworkHref(org, shell.memory))}
            >
              {t("cowork.memory")}
            </DropdownMenuItem>
          )}
          <DropdownMenuItem onSelect={() => go(`${coworkHref(org)}/trash`)}>
            {t("cowork.w.trash")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  );
}
