"use client";

import { useRef, useState } from "react";

import type { Locale } from "@/lib/locale";

import { AgeBox } from "./age-box";
import { AppleSignInButton } from "./apple-sign-in-button";
import { ConsentLine } from "./consent-line";
import { EmailCodeForm } from "./email-code-form";
import { GoogleSignInButton } from "./google-sign-in-button";
import { PasswordRegisterForm } from "./password-register-form";

/**
 * Every way to make an account, under the one confirmation all of them
 * need: that the person is 14 or older (garam ADR-0421). It starts
 * unchecked, and until it is checked no form below it is sent; pressing
 * one says why at the box and moves there. garam holds the same rule, so
 * the box is how a person learns of it and not what enforces it.
 *
 * An address makes the account where this garam mails codes, and a
 * username where it does not (garam ADR-0421 decision 17). `next` is where
 * a provider's sign-in and an address's land, an invitation among them;
 * `invitationToken` and `continueTo` are the username form's. One line
 * under all of them says what making an account agrees to.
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
  const [confirmed, setConfirmed] = useState(false);
  const [asked, setAsked] = useState(false);
  const box = useRef<HTMLInputElement>(null);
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
      <AgeBox
        box={box}
        confirmed={confirmed}
        onChange={setConfirmed}
        refused={asked && !confirmed}
        locale={locale}
      />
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
      {providers.includes("email") ? (
        <EmailCodeForm
          purpose="register"
          next={next}
          providers={providers}
          ageConfirmed={confirmed}
          locale={locale}
        />
      ) : (
        <PasswordRegisterForm
          invitationToken={invitationToken}
          continueTo={continueTo}
          ageConfirmed={confirmed}
          locale={locale}
        />
      )}
      <ConsentLine locale={locale} />
    </div>
  );
}
