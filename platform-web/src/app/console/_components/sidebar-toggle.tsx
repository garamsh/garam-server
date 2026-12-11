"use client";

import { PanelLeftClose, PanelLeftOpen } from "lucide-react";

import { Button } from "@garam/design/ui/button";
import { useSidebar } from "@garam/design/ui/sidebar";

/**
 * Hides the expanded sidebar, or shows the collapsed one again. The
 * phone's sheet closes by itself, so it carries neither.
 */
export function SidebarToggle({ action }: { action: "hide" | "show" }) {
  const { setOpen, isMobile } = useSidebar();
  if (isMobile) return null;
  const hide = action === "hide";
  const Icon = hide ? PanelLeftClose : PanelLeftOpen;
  const label = hide ? "Hide sidebar" : "Show sidebar";
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={label}
      title={`${label} (Ctrl+B)`}
      onClick={() => setOpen(!hide)}
      className={
        hide
          ? "shrink-0 group-data-[collapsible=icon]:hidden"
          : "hidden group-data-[collapsible=icon]:flex"
      }
    >
      <Icon aria-hidden />
    </Button>
  );
}
