"use client";

import { Button } from "@garam/design/ui/button";
import { Menu } from "lucide-react";

import { useTranslator } from "@/lib/messages/locale-context";

/**
 * Asks the shell for its sidebar, from a page that draws its own bar
 * where there is no room for the sidebar.
 */
export const OPEN_SIDEBAR = "garam:open-sidebar";

export function OpenMenu() {
  const t = useTranslator();
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      // The console has a bar of its own to open its menu from.
      data-open-menu=""
      className="-ml-2 size-11 md:hidden"
      aria-label={t("shell.sidebar")}
      onClick={() => window.dispatchEvent(new Event(OPEN_SIDEBAR))}
    >
      <Menu className="size-5" strokeWidth={1.7} />
    </Button>
  );
}
