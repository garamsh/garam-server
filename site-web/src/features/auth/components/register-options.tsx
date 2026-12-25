"use client";

import { useId, useRef, useState } from "react";

import { FieldError } from "@garam/design/ui/field";

import type { Locale } from "@/lib/locale";

import { AUTH_WORDS } from "../words";
import { AppleSignInButton } from "./apple-sign-in-button";
import { GoogleSignInButton } from "./google-sign-in-button";
import { PasswordRegisterForm } from "./password-register-form";

/**
 * Every way to make an account, under the one confirmation all of them
 * need: that the person is 14 or older (garam ADR-0421). It starts
 * unchecked, and until it is checked no form below it is sent; pressing
 * one says why at the box and moves there. garam holds the same rule, so
 * the box is how a person learns of it and not what enforces it.
 *
 * `next` is where a provider's sign-in lands, and `invitationToken` and
 * `continueTo` are the password form's.
 */
export function RegisterOptions({
  providers,
  next,
  invitationToken,
  continueTo,
  locale,
}: {
  providers: readonly string[];
  next: string;
  invitationToken: string | null;
  continueTo: string | null;
  locale: Locale;
}) {
  const words = AUTH_WORDS[locale];
  const [confirmed, setConfirmed] = useState(false);
  const [asked, setAsked] = useState(false);
  const box = useRef<HTMLInputElement>(null);
  const errorId = useId();
  const refused = asked && !confirmed;
  return (
    <div
      className="flex flex-col gap-5"
      onSubmitCapture={(event) => {
        if (confirmed) return;
        event.preventDefault();
        event.stopPropagation();
        setAsked(true);
        box.current?.focus();
      }}
    >
      <div className="flex flex-col gap-1.5">
        <label className="flex items-center gap-2.5 pointer-coarse:min-h-11">
          <input
            ref={box}
            type="checkbox"
            checked={confirmed}
            onChange={(event) => setConfirmed(event.target.checked)}
            aria-invalid={refused || undefined}
            aria-describedby={refused ? errorId : undefined}
            className="size-4 accent-primary"
          />
          {words.ageConfirmed}
        </label>
        {refused && (
          <FieldError id={errorId}>{words.ageUnconfirmed}</FieldError>
        )}
      </div>
      {(providers.includes("apple") || providers.includes("google")) && (
        <div className="flex flex-col gap-3">
          {providers.includes("apple") && (
            <AppleSignInButton
              next={next}
              ageConfirmed={confirmed}
              locale={locale}
            />
          )}
          {providers.includes("google") && (
            <GoogleSignInButton
              next={next}
              ageConfirmed={confirmed}
              locale={locale}
            />
          )}
        </div>
      )}
      <PasswordRegisterForm
        invitationToken={invitationToken}
        continueTo={continueTo}
        ageConfirmed={confirmed}
        locale={locale}
      />
    </div>
  );
}
