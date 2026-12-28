"use client";

import { XIcon } from "lucide-react";
import { usePathname, useSearchParams } from "next/navigation";
import { useState } from "react";

import { Button } from "@garam/design/ui/button";

import type { SignInChange } from "@/features/auth";
import { ACCOUNT_PATH, appAccountOf } from "@/lib/account-path";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { CHANGES_CLOSED_COOKIE, closedValue } from "@/lib/sign-in-changes";

import { useDay } from "./use-day";
import { wayName } from "./way-name";

// Longer than garam tells of a change.
const CLOSED_SECONDS = 60 * 60 * 24 * 60;

/**
 * The newest change this browser did not close, one at a time: closing it
 * shows the one before. `methods` is where the ways are changed, which
 * the account screen holds where the app named another account.
 */
export function SignInNotice({
  account,
  changes,
  closed: closedBefore,
  methods,
}: {
  /** Who the browser is signed in as. */
  account: string;
  changes: SignInChange[];
  closed: string[];
  methods: string;
}) {
  const t = useTranslator();
  const [closed, setClosed] = useState(closedBefore);
  const [newest] = changes
    .filter((change) => !closed.includes(change.id))
    .sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  const day = useDay(newest?.at, useLocale());
  const held = useOtherThanApp(account);
  if (newest === undefined) return null;
  const { id, kind, change } = newest;
  const name = wayName(kind);

  function close() {
    // One garam no longer tells of needs no keeping.
    const kept = [...closed, id].filter((one) =>
      changes.some((told) => told.id === one),
    );
    keepClosed(kept);
    setClosed(kept);
  }

  return (
    <div
      data-top-line
      className="flex min-h-13 items-center gap-3 border-b py-1.5 pr-5 pl-4 max-sm:flex-wrap md:pl-10"
    >
      <p
        role="status"
        className="min-w-0 flex-1 text-sm break-keep max-sm:basis-full"
      >
        {name === null
          ? t(
              change === "added"
                ? "shell.ways.addedOther"
                : "shell.ways.removedOther",
              { date: day },
            )
          : t(change === "added" ? "shell.ways.added" : "shell.ways.removed", {
              date: day,
              name: t(name),
            })}
      </p>
      {held ? (
        <Button variant="outline" size="sm" disabled>
          {t("shell.ways.title")}
        </Button>
      ) : (
        <Button asChild variant="outline" size="sm">
          {/* The site's page, on its own origin. */}
          <a href={methods}>{t("shell.ways.title")}</a>
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t("shell.ways.close")}
        onClick={close}
      >
        <XIcon aria-hidden />
      </Button>
    </div>
  );
}

/** Whether this is the account screen holding `account` for the app's. */
function useOtherThanApp(account: string): boolean {
  const path = usePathname();
  const named = useSearchParams()?.getAll("account");
  if (path !== ACCOUNT_PATH || named?.length !== 1) return false;
  const app = appAccountOf(named[0]);
  return app !== null && app !== account;
}

function keepClosed(ids: readonly string[]) {
  document.cookie = `${CHANGES_CLOSED_COOKIE}=${closedValue(ids)}; Path=/console; Max-Age=${CLOSED_SECONDS}; SameSite=Lax`;
}
