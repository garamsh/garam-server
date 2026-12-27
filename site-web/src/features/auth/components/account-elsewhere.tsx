"use client";

import { useEffect, useRef } from "react";

import { Button } from "@garam/design/ui/button";

import type { Locale } from "@/lib/locale";

import { isProvider, nameOf, withAny, type SignInKind } from "../kinds";
import { AUTH_WORDS } from "../words";
import { AuthTitle } from "./auth-card";
import { OUTLINE_ACTION } from "./fields";
import { ProviderButtons } from "./provider-buttons";

/**
 * What a right code shows where only accounts signed in to by a provider
 * have the address (garam ADR-0462 decision 12): which provider, its
 * button, and making another account where the person was making one.
 */
export function AccountElsewhere({
  email,
  accounts,
  next,
  another,
  locale,
}: {
  email: string;
  accounts: SignInKind[];
  next: string;
  another?: { make: () => void; busy: boolean };
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const text = useRef<HTMLParagraphElement>(null);
  // The control that led here is gone, so the text takes its focus.
  useEffect(() => text.current?.focus(), []);
  return (
    <>
      <AuthTitle>{words.existsTitle}</AuthTitle>
      <p className="mt-3 font-semibold wrap-anywhere">{email}</p>
      <p
        ref={text}
        tabIndex={-1}
        className="mt-2 text-muted-foreground break-keep outline-none"
      >
        {words.elsewhereBody({
          name: accounts.map((kind) => nameOf(kind, locale)).join(", "),
          by: withAny(accounts, locale),
        })}
      </p>
      <div className="mt-5 flex flex-col gap-3">
        <ProviderButtons
          providers={accounts.filter(isProvider)}
          next={next}
          locale={locale}
        />
        {another !== undefined && (
          <Button
            type="button"
            variant="outline"
            disabled={another.busy}
            onClick={another.make}
            className={OUTLINE_ACTION}
          >
            {another.busy ? words.creating : words.newAccount}
          </Button>
        )}
      </div>
    </>
  );
}
