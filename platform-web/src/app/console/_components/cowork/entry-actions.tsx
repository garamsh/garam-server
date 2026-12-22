"use client";

import { MoreHorizontal, Plus, Trash2 } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { createCoworkPort, readTree } from "@/features/orgs/actions";
import { cn } from "@garam/design/lib/utils";
import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { SIDEBAR_ACTION } from "../sidebar-row";
import { coworkHref } from "./links";
import { useShellCowork } from "./report";
import { notify } from "./toasts";

/**
 * The end of Cowork's row in the menu: a new page at the top of the
 * tree, after the last, and under ⋯ the trash.
 */
export function CoworkEntryActions({
  onNavigate,
}: {
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const router = useRouter();
  const shell = useShellCowork();
  const [making, setMaking] = useState(false);
  if (!shell) return null;
  const { org, tree, timeZone, mayWrite } = shell;

  const create = async () => {
    setMaking(true);
    try {
      const last = Object.values(readTree(tree, timeZone))
        .filter((page) => page.parent === null)
        .sort((a, b) => a.order - b.order)
        .at(-1);
      const port = createCoworkPort(org, { timeZone });
      const made = await port.createPage(null, last?.id);
      onNavigate?.();
      router.push(coworkHref(org, made.id));
    } catch (error) {
      notify(error instanceof Error ? error.message : String(error));
    } finally {
      setMaking(false);
    }
  };

  return (
    <>
      {mayWrite && (
        <button
          type="button"
          disabled={making}
          onClick={() => void create()}
          aria-label={t("cowork.w.newPage")}
          title={t("cowork.w.newPage")}
          className={cn(SIDEBAR_ACTION, "right-8 max-md:right-11")}
        >
          <Plus aria-hidden className="size-3.75" />
        </button>
      )}
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            type="button"
            aria-label={t("cowork.w.more")}
            title={t("cowork.w.more")}
            className={cn(
              SIDEBAR_ACTION,
              "right-1.5 max-md:right-0 data-[state=open]:bg-sidebar-accent",
            )}
          >
            <MoreHorizontal aria-hidden className="size-3.75" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem asChild>
            <IntentLink href={`${coworkHref(org)}/trash`} onClick={onNavigate}>
              <Trash2 />
              {t("cowork.w.trash")}
            </IntentLink>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  );
}
