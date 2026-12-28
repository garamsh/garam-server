"use client";

import { useTranslator } from "@/lib/messages/locale-context";

import { IntentLink } from "../intent-link";
import { orgHref } from "../navigation";
import { useOrgShell } from "../org-shell";
import { useConsoleScreen } from "./screen";
import { consoleRowOf } from "./sections";

/** Where the console's screen on show is: the organization, then its row. */
export function ConsoleCrumbs() {
  const t = useTranslator();
  const screen = useConsoleScreen(null);
  const shell = useOrgShell(screen?.org ?? null);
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
      </ol>
    </nav>
  );
}
