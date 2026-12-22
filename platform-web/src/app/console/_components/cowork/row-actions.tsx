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
  "absolute top-1 flex size-6 items-center justify-center rounded text-muted-foreground outline-none hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 max-md:top-0 max-md:size-11";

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
  const create = async () => {
    const last = Object.values(readTree(shell.tree, shell.timeZone))
      .filter((p) => p.parent === null)
      .sort((a, b) => a.order - b.order)
      .at(-1);
    try {
      const made = await port.createPage(null, last?.id);
      go(coworkHref(org, made.id));
    } catch (error) {
      notify(error instanceof Error ? error.message : String(error));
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
          className={`${ACTION} right-15 max-md:right-20`}
        >
          <Plus aria-hidden className="size-4" />
        </button>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t("cowork.w.rowMore")}
          title={t("cowork.w.rowMore")}
          className={`${ACTION} right-8 max-md:right-9`}
        >
          <MoreHorizontal aria-hidden className="size-4" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          <DropdownMenuItem onSelect={() => go(coworkHref(org))}>
            {t("cowork.w.home")}
          </DropdownMenuItem>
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
