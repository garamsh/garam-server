"use client";

import dynamic from "next/dynamic";
import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";

import { isUnknownOrg, parseConsolePath, type ConsoleOrg } from "./navigation";

const loadDialog = () =>
  import("./command-palette-dialog").then(
    (module) => module.CommandPaletteDialog,
  );

// cmdk and the dialog load on first open, not with every page.
const CommandPaletteDialog = dynamic(loadDialog, { ssr: false });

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
 * Jumps anywhere in the console from the keyboard, with no control on
 * screen (mockup 8 has no top bar): ⌘K or Ctrl+K from
 * anywhere, and `/` from anywhere text is not being typed. `.` from
 * there opens it on the page's own actions alone. None opens it over
 * an alert dialog, which holds the visitor until they answer it — a
 * secret shown once among them. It finds the organization's members,
 * agents, teams and projects by name, and lists its
 * sections, the page's actions, the caller's organizations and the
 * theme. `orgs` is null when the list was not answered.
 */
export function CommandPalette({
  orgs,
}: {
  orgs: readonly ConsoleOrg[] | null;
}) {
  const [open, setOpen] = useState(false);
  const [requested, setRequested] = useState(false);
  const [actionsOnly, setActionsOnly] = useState(false);
  const location = parseConsolePath(usePathname());

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      const chord =
        event.key.toLowerCase() === "k" && (event.metaKey || event.ctrlKey);
      const bare =
        !event.metaKey &&
        !event.ctrlKey &&
        !event.altKey &&
        !typing(event.target);
      const slash = event.key === "/" && bare;
      const dot = event.key === "." && bare;
      if (!chord && !slash && !dot) return;
      if (document.querySelector('[role="alertdialog"]')) return;
      event.preventDefault();
      setRequested(true);
      setActionsOnly(dot);
      setOpen((wasOpen) => (chord ? !wasOpen : true));
    }
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  const org =
    location.kind === "org" && !isUnknownOrg(location, orgs)
      ? location.org
      : null;

  return (
    <>
      {requested && (
        <CommandPaletteDialog
          open={open}
          onOpenChange={setOpen}
          actionsOnly={actionsOnly}
          org={org}
          orgs={orgs}
        />
      )}
    </>
  );
}
