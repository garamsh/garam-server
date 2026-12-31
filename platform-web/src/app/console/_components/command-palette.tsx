"use client";

import dynamic from "next/dynamic";
import { useEffect, useState } from "react";

import { isUnknownOrg, type ConsoleOrg } from "./navigation";
import { useConsoleLocation, useMenuOrg } from "./org-shell";

const loadDialog = () =>
  import("./command-palette-dialog").then(
    (module) => module.CommandPaletteDialog,
  );

// cmdk and the dialog load on first open, not with every page.
const CommandPaletteDialog = dynamic(loadDialog, { ssr: false });

/** The event a control on screen sends to open the palette. */
/** The event a control dispatches to open the palette. */
export const OPEN_PALETTE = "garam:open-palette";

/** Opens the palette from a control, as Ctrl+K does from the keyboard. */
export function openPalette(): void {
  window.dispatchEvent(new Event(OPEN_PALETTE));
}

/** Opens the palette on Cowork's pages and files alone. */
export function openCoworkPalette(): void {
  window.dispatchEvent(new CustomEvent(OPEN_PALETTE, { detail: "cowork" }));
}

/** Whether a key press landed where text is being typed. */
function typing(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return (
    target.isContentEditable ||
    target instanceof HTMLInputElement ||
    target instanceof HTMLTextAreaElement ||
    target instanceof HTMLSelectElement
  );
}

/**
 * Jumps anywhere in the console from the keyboard, or from the
 * sidebar's search field (ADR-0355): ⌘K or Ctrl+K from
 * anywhere, and `/` from anywhere text is not being typed. `.` from
 * there opens it on the page's own actions alone. None opens it over
 * an alert dialog, which holds the visitor until they answer it — a
 * secret shown once among them. It finds the organization's members,
 * agents, teams, projects and Cowork pages by name, and lists its
 * sections, the page's actions, the caller's organizations and the
 * theme. `orgs` is null when the list was not answered.
 */
export function CommandPalette({
  orgs,
  chosen = null,
}: {
  orgs: readonly ConsoleOrg[] | null;
  /** The organization a screen of none offers. */
  chosen?: string | null;
}) {
  const [open, setOpen] = useState(false);
  const [requested, setRequested] = useState(false);
  const [actionsOnly, setActionsOnly] = useState(false);
  const [coworkOnly, setCoworkOnly] = useState(false);
  const location = useConsoleLocation();
  const menuOrg = useMenuOrg(chosen);

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      const chord =
        event.key.toLowerCase() === "k" && (event.metaKey || event.ctrlKey);
      const bare =
        !event.metaKey &&
        !event.ctrlKey &&
        !event.altKey &&
        !typing(event.target);
      // The console's bar has a search of its own, which takes the slash.
      const slash =
        event.key === "/" &&
        bare &&
        !document.querySelector("[data-console-search]");
      const dot = event.key === "." && bare;
      if (!chord && !slash && !dot) return;
      if (document.querySelector('[role="alertdialog"]')) return;
      event.preventDefault();
      setRequested(true);
      setActionsOnly(dot);
      setCoworkOnly(false);
      setOpen((wasOpen) => (chord ? !wasOpen : true));
    }
    function onOpen(event: Event) {
      setRequested(true);
      setActionsOnly(false);
      setCoworkOnly((event as CustomEvent).detail === "cowork");
      setOpen(true);
    }
    window.addEventListener("keydown", onKeyDown);
    window.addEventListener(OPEN_PALETTE, onOpen);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      window.removeEventListener(OPEN_PALETTE, onOpen);
    };
  }, []);

  const org = isUnknownOrg(location, orgs) ? null : menuOrg;

  return (
    <>
      {requested && (
        <CommandPaletteDialog
          open={open}
          onOpenChange={setOpen}
          actionsOnly={actionsOnly}
          coworkOnly={coworkOnly}
          org={org}
          orgs={orgs}
        />
      )}
    </>
  );
}
