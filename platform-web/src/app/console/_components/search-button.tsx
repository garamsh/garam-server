"use client";

import { Search } from "lucide-react";
import { useSyncExternalStore } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { openPalette } from "./command-palette";

/** "⌘" on a Mac and "Ctrl" elsewhere, read once the page runs. */
function useModifier(): string {
  return useSyncExternalStore(
    () => () => {},
    () => (/Mac|iPhone|iPad/u.test(navigator.platform) ? "⌘" : "Ctrl"),
    () => "Ctrl",
  );
}

/** The search field that opens the command palette, its shortcut shown. */
export function SearchButton() {
  const t = useTranslator();
  const modifier = useModifier();
  return (
    <div className="px-2 pb-2">
      <button
        type="button"
        onClick={openPalette}
        className="flex h-8 w-full items-center gap-2 rounded-md border bg-background max-md:h-11 px-2 text-sm text-muted-foreground shadow-xs outline-none transition-colors duration-150 hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50"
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
