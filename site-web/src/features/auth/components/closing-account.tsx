"use client";

import { useActionState, useEffect, useSyncExternalStore } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Card, CardContent, CardHeader } from "@garam/design/ui/card";
import { RETURN_PARAM } from "@garam/platform-sdk-ts/return-path";

import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { navigate } from "@/lib/navigate";

import {
  keepAccount,
  signOutOfClosing,
  type KeepAccountState,
} from "../actions";
import { SCRIPTED_PARAM } from "../scripted-param";
import { AUTH_WORDS } from "../words";

const initialState: KeepAccountState = { status: "idle" };

/**
 * What somebody signed in to an account being deleted sees in place of
 * the ways in (garam ADR-0420): when it is erased, or which organizations
 * hold that up past the date, with keeping the account and signing out.
 * `next` is where the sign-in was going.
 */
export function ClosingAccount({
  nickname,
  dueAt,
  heldBy,
  next,
  locale,
}: {
  nickname: string;
  dueAt: string;
  /** The names of the organizations that hold it up; empty where none. */
  heldBy: string[];
  next: string;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const hydrated = useHydrated();
  const [state, keep, pending] = useActionState(keepAccount, initialState);
  useEffect(() => {
    if (state.status === "redirect") navigate(state.to);
  }, [state]);
  const day = useDay(dueAt, locale);
  const erasing = state.status === "erasing";
  const busy = pending || state.status === "redirect";

  return (
    <Card className="w-full max-w-sm [--card-spacing:--spacing(6)]">
      <CardHeader>
        <h1
          // Said again where it changes under the person.
          aria-live="polite"
          className="text-2xl font-semibold tracking-tight text-balance break-keep"
        >
          {erasing
            ? words.accountErasing
            : heldBy.length > 0
              ? words.notErasedYet
              : words.erasedOn(day)}
        </h1>
        <p className="text-muted-foreground wrap-anywhere">
          {words.account(nickname)}
        </p>
      </CardHeader>
      <CardContent className="flex flex-col gap-5">
        {!erasing && heldBy.length > 0 && (
          <>
            <ul className="flex flex-col gap-1">
              {heldBy.map((name) => (
                <li key={name} className="wrap-anywhere">
                  {name}
                </li>
              ))}
            </ul>
            <p className="text-pretty break-keep">{words.handOverFirst}</p>
          </>
        )}
        {state.status === "error" && <Refusal>{state.message}</Refusal>}
        <div className="flex flex-col gap-3">
          {!erasing && (
            <form action={keep}>
              <input type="hidden" name={RETURN_PARAM} value={next} />
              <Button
                type="submit"
                disabled={busy}
                className="h-10 w-full pointer-coarse:h-11"
              >
                {busy ? words.keepingAccount : words.keepAccount}
              </Button>
            </form>
          )}
          <form action={signOutOfClosing}>
            <input type="hidden" name={RETURN_PARAM} value={next} />
            {hydrated && (
              <input type="hidden" name={SCRIPTED_PARAM} value="1" />
            )}
            <Button
              type="submit"
              variant="outline"
              disabled={busy}
              className="h-10 w-full pointer-coarse:h-11"
            >
              {words.signOut}
            </Button>
          </form>
        </div>
      </CardContent>
    </Card>
  );
}

/** The reader's zone never changes under a mounted page. */
function subscribe() {
  return () => {};
}

/**
 * The day of `at` in the reader's zone. The server does not know the
 * zone, so it writes the day in UTC until the browser hydrates.
 */
function useDay(at: string, locale: Locale): string {
  const day = (timeZone?: string) =>
    new Intl.DateTimeFormat(locale, { dateStyle: "long", timeZone }).format(
      new Date(at),
    );
  return useSyncExternalStore(
    subscribe,
    () => day(),
    () => day("UTC"),
  );
}
