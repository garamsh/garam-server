"use client";

import { useSyncExternalStore } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { orgHref } from "../navigation";
import { useOrgShell } from "../org-shell";
import { useConsoleScreen } from "./screen";
import { consoleRowOf } from "./sections";

// The names of the things pages below a row show, which only those pages
// read, each by its own address.
const leaves = new Map<string, string>();
const heard = new Set<() => void>();
const hear = (changed: () => void) => {
  heard.add(changed);
  return () => heard.delete(changed);
};

/** Names the last crumb at `address` and at the pages below it. */
export function setCrumbLeaf(address: string, name: string) {
  leaves.set(address, name);
  heard.forEach((changed) => changed());
}

const leafAt = (path: string) =>
  [...leaves].find(
    ([address]) => path === address || path.startsWith(`${address}/`),
  )?.[1];

/** Where the console's screen on show is: the organization, then its row. */
export function ConsoleCrumbs() {
  const t = useTranslator();
  const screen = useConsoleScreen(null);
  const shell = useOrgShell(screen?.org ?? null);
  const last = useSyncExternalStore(
    hear,
    () => (screen === null ? undefined : leafAt(screen.path)),
    () => undefined,
  );
  if (screen === null) return null;
  const row = consoleRowOf(screen.segment);
  if (row === undefined) return null;
  const home = orgHref(screen.org, row.segment);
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
