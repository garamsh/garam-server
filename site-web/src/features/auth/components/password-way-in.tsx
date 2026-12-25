"use client";

import { useEffect, useRef, useState } from "react";

import type { Locale } from "@/lib/locale";

import { EmailCodeForm } from "./email-code-form";
import { PasswordSignInForm } from "./password-sign-in-form";

/**
 * Signing in with a password, and, where this garam mails codes, the way
 * back in for who forgot theirs, in the form's place on the same page.
 */
export function PasswordWayIn({
  next = null,
  providers,
  locale,
}: {
  next?: string | null;
  providers: readonly string[];
  locale: Locale;
}) {
  const [forgot, setForgot] = useState(false);
  const signIn = useRef<HTMLDivElement>(null);
  const [returned, setReturned] = useState(false);
  // The control that led back is gone, so the first field takes its focus.
  useEffect(() => {
    if (returned)
      signIn.current
        ?.querySelector<HTMLInputElement>("input:not([type=hidden])")
        ?.focus();
  }, [returned]);
  if (forgot) {
    return (
      <EmailCodeForm
        purpose="reset"
        next={next}
        providers={providers}
        onBack={() => {
          setForgot(false);
          setReturned(true);
        }}
        locale={locale}
      />
    );
  }
  return (
    <div ref={signIn} className="w-full">
      <PasswordSignInForm
        next={next}
        onForgot={
          providers.includes("email")
            ? () => {
                setForgot(true);
                setReturned(false);
              }
            : undefined
        }
        locale={locale}
      />
    </div>
  );
}
