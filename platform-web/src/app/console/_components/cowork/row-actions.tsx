"use client";

import { MoreHorizontal } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";

import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { offersNewDrawer } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";

import { coworkHref } from "./links";
import { askNewDrawer } from "./new-page";

/**
 * What the sidebar's Cowork row offers without entering it: Cowork in a
 * new tab, a new drawer and its trash (ADR-0423).
 */
export function CoworkRowMore({
  org,
  onNavigate,
}: {
  org: string;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const router = useRouter();
  const [drawers, setDrawers] = useState(false);
  const ask = (open: boolean) => {
    if (!open) return;
    // A question that fails offers no drawer.
    offersNewDrawer(org).then(setDrawers, () => setDrawers(false));
  };
  return (
    <DropdownMenu onOpenChange={ask}>
      <DropdownMenuTrigger
        aria-label={t("cowork.w.rowMore")}
        title={t("cowork.w.rowMore")}
        className="flex size-6 items-center justify-center rounded text-muted-foreground outline-none hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring max-md:size-11"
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
        {drawers && (
          <DropdownMenuItem
            onSelect={() => {
              onNavigate?.();
              askNewDrawer(org);
              router.push(coworkHref(org));
            }}
          >
            {t("cowork.w.newDrawer")}
          </DropdownMenuItem>
        )}
        <DropdownMenuItem
          onSelect={() => {
            onNavigate?.();
            router.push(`${coworkHref(org)}/trash`);
          }}
        >
          {t("cowork.w.trash")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
