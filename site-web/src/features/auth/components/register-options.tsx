"use client";

import type { Locale } from "@/lib/locale";

import { AUTH_WORDS } from "../words";
import { AuthTitle } from "./auth-card";
import { useConsent } from "./consent-boxes";
import { EmailRegisterForm } from "./email-register-form";
import { PasswordRegisterForm } from "./password-register-form";
import { offersProvider, ProviderButtons } from "./provider-buttons";

/**
 * The register card: the providers' buttons, then the fields, the two
 * boxes every account asks for (garam ADR-0421), the button and the way
 * to sign in instead. A provider's button is not held back by the boxes:
 * a first sign-in without both comes back to ask.
 *
 * An address makes the account where this garam mails codes, and a
 * username where it does not (garam ADR-0421 decision 17). `next` is where
 * a provider's sign-in and an address's land, an invitation among them;
 * `invitationToken` and `continueTo` are the username form's. `intro` is
 * what the page says between the title and the ways, and `footer` the way
 * to sign in; both belong to the first step, which the address form
 * leaves once it has mailed a code.
 */
export function RegisterOptions({
  title,
  intro,
  footer,
  providers,
  next,
  invitationToken,
  continueTo,
  locale,
}: {
  title: string;
  intro?: React.ReactNode;
  footer?: React.ReactNode;
  providers: readonly string[];
  next: string;
  invitationToken: string | null;
  continueTo: string | null;
  locale: Locale;
}) {
  const consent = useConsent();
  const header = (
    <>
      <AuthTitle>{title}</AuthTitle>
      {intro}
      {offersProvider(providers) && (
        <>
          <div className="mt-5">
            <ProviderButtons
              providers={providers}
              next={next}
              // The provider makes the account, so the age goes with it only
              // once the terms are agreed to as well.
              ageConfirmed={consent.age && consent.terms}
              intent="continue"
              locale={locale}
            />
          </div>
          <p className="mt-4.5 flex items-center gap-3.5 text-muted-foreground before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border">
            {AUTH_WORDS[locale].or}
          </p>
        </>
      )}
    </>
  );
  if (providers.includes("email")) {
    return (
      <EmailRegisterForm
        header={header}
        footer={footer}
        consent={consent}
        next={next}
        locale={locale}
      />
    );
  }
  return (
    <>
      {header}
      <PasswordRegisterForm
        consent={consent}
        invitationToken={invitationToken}
        continueTo={continueTo}
        locale={locale}
      />
      {footer}
    </>
  );
}
