"use client";

import { useSyncExternalStore } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { orgHref } from "../navigation";
import { useOrgShell } from "../org-shell";
import { useConsoleScreen } from "./screen";
import { consoleRowOf } from "./sections";

// The name of the thing a page below a row shows, which only the page
// reads. It is said under the address it was read at, and no other.
let leaf: { under: string; name: string } | undefined;
const heard = new Set<() => void>();
const hear = (changed: () => void) => {
  heard.add(changed);
  return () => heard.delete(changed);
};

/** Names the last crumb of a page under `under`. */
export function setCrumbLeaf(under: string, name: string) {
  leaf = { under, name };
  heard.forEach((changed) => changed());
}

/** Where the console's screen on show is: the organization, then its row. */
export function ConsoleCrumbs() {
  const t = useTranslator();
  const screen = useConsoleScreen(null);
  const shell = useOrgShell(screen?.org ?? null);
  const named = useSyncExternalStore(
    hear,
    () => leaf,
    () => undefined,
  );
  if (screen === null) return null;
  const row = consoleRowOf(screen.segment);
  if (row === undefined) return null;
  const home = orgHref(screen.org, row.segment);
  const last =
    named && screen.path.startsWith(named.under) ? named.name : undefined;
  return (
    <nav aria-label={t("console.crumbs")} data-console-crumbs="">
      <ol>
        <li>
          <IntentLink href={orgHref(screen.org, "members")}>
            {shell?.name ?? screen.org}
          </IntentLink>
        </li>
        <li aria-hidden>/</li>
        <li>
          {screen.path === home ? (
            <span aria-current="page">{t(row.label)}</span>
          ) : (
            <IntentLink href={home}>{t(row.label)}</IntentLink>
          )}
        </li>
        {last !== undefined && (
          <>
            <li aria-hidden>/</li>
            <li>
              <span aria-current="page">{last}</span>
            </li>
          </>
        )}
      </ol>
    </nav>
  );
}
