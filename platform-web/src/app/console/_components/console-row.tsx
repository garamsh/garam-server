"use client";

import { useTranslator } from "@/lib/messages/locale-context";

import { ConsoleMark } from "./console-mark";
import { IntentLink } from "./intent-link";

/** The way into the garam console, above the settings (ADR-0466). */
export function ConsoleRow({
  href,
  onNavigate,
}: {
  href: string;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  return (
    <IntentLink
      href={href}
      onClick={onNavigate}
      className="flex h-8 w-full items-center gap-2 rounded-md px-3 text-sm transition-colors outline-none hover:bg-sidebar-accent focus-visible:ring-2 focus-visible:ring-sidebar-ring max-md:h-11"
    >
      <ConsoleMark
        aria-hidden
        className="size-4 shrink-0 text-muted-foreground"
      />
      <span className="truncate">{t("shell.console")}</span>
    </IntentLink>
  );
}
