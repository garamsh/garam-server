"use client";

import { MoreHorizontal, Plus } from "lucide-react";
import { useRouter } from "next/navigation";

import { readTree } from "@/features/orgs/actions";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import { usePort } from "./ports";
import { useShellCowork, type ShellCowork } from "./report";
import { notify } from "./toasts";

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
  const port = usePort(shell.people.find((p) => p.you)?.id ?? "", org);
  const go = (href: string) => {
    onNavigate?.();
    router.push(href);
  };
  const create = async (drawer = false) => {
    const last = Object.values(readTree(shell.tree, shell.timeZone))
      .filter((p) => p.parent === null)
      .sort((a, b) => a.order - b.order)
      .at(-1);
    try {
      const made = await port.createPage(null, last?.id, { drawer });
      go(coworkHref(org, made.id));
    } catch (error) {
      // A server that knows no drawers leaves a page behind, and is said so.
      const lost =
        (error as { code?: string }).code === "cowork.drawer_unknown";
      notify(
        lost
          ? t("cowork.pageNoDrawer")
          : error instanceof Error
            ? error.message
            : String(error),
      );
    }
  };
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
