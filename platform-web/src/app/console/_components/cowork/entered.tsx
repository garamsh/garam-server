"use client";

import { CoworkMenu } from "@garam/design/cowork/menu/cowork-menu.tsx";
import { Folder } from "lucide-react";
import { usePathname, useSearchParams } from "next/navigation";
import { useEffect } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { parseConsolePath } from "../navigation";
import { coworkHref, TYPE_ICON } from "./links";
import { favoritesOf, useCoworkMenu } from "./menu";
import { useShellCowork } from "./report";
import { CoworkColumn } from "./tree-column";

// The last address outside Cowork, where its way back leads, and the
// organization the menu was of there. Held here since the sheet's menu
// mounts only while it is open.
let outside: { org: string; href: string } | null = null;

/**
 * Where Cowork was entered from, or null where it was opened by address
 * or another organization has been chosen since.
 */
export function useCameFrom(entered: boolean, org: string): string | null {
  const path = usePathname();
  const query = useSearchParams().toString();
  useEffect(() => {
    if (outside && outside.org !== org) outside = null;
    if (!entered) outside = { org, href: query ? `${path}?${query}` : path };
  }, [entered, org, path, query]);
  return outside?.org === org ? outside.href : null;
}

/** What the menu holds once Cowork is entered (ADR-0423). */
export function CoworkEntered({
  org,
  onNavigate,
}: {
  org: string;
  onNavigate?: () => void;
}) {
  const t = useTranslator();
  const location = parseConsolePath(usePathname());
  const current = location.kind === "org" ? location.item : undefined;
  const shell = useShellCowork();
  const { menu } = useCoworkMenu(org);
  const known = new Map(
    [...(shell?.pins ?? []), ...(shell?.tree ?? [])].map((p) => [p.id, p]),
  );
  // A favorite of a page no longer to be read draws no row.
  const favorites = favoritesOf(menu, shell?.pins ?? []).flatMap(
    (id) => known.get(id) ?? [],
  );
  return (
    <CoworkMenu
      sectioned
      words={{
        recent: t("cowork.recent"),
        favorites: t("cowork.favorites"),
        pages: t("cowork.w.pages"),
        untitled: t("cowork.w.untitled"),
      }}
      recent={{
        href: coworkHref(org),
        current: current === undefined || current === null,
        onSelect: onNavigate,
      }}
      files={{
        label: t("cowork.files"),
        href: `${coworkHref(org)}/files`,
        current: current === "files",
        onSelect: onNavigate,
      }}
      favorites={favorites.map((pin) => ({
        id: pin.id,
        icon: pin.sheet?.folder ? Folder : TYPE_ICON[pin.kind],
        title: pin.title,
        href: coworkHref(org, pin.id),
        current: pin.id === current,
        onSelect: onNavigate,
      }))}
    >
      <CoworkColumn onNavigate={onNavigate} />
    </CoworkMenu>
  );
}
