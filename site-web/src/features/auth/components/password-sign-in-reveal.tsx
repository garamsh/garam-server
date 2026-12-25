"use client";

import { useEffect, useRef, useState } from "react";

import { Button } from "@garam/design/ui/button";

import type { Locale } from "@/lib/locale";

import { AUTH_WORDS } from "../words";
import { PasswordWayIn } from "./password-way-in";

/**
 * The password way in under the provider buttons (#2460 §9). An
 * account that holds only a password has no provider to press, so the
 * page keeps the form one press away rather than leaving it out: the
 * button, outlined and as wide as the provider buttons above it,
 * reveals the same form on the same page.
 */
export function PasswordSignInReveal({
  next = null,
  providers,
  locale,
}: {
  next?: string | null;
  providers: readonly string[];
  locale: Locale;
}) {
  const [open, setOpen] = useState(false);
  const formBox = useRef<HTMLDivElement>(null);
  // The button unmounts as the form mounts, which would drop keyboard and
  // screen-reader focus to the page; the username field takes it.
  useEffect(() => {
    if (open)
      formBox.current
        ?.querySelector<HTMLInputElement>('input[name="username"]')
        ?.focus();
  }, [open]);
  if (open) {
    return (
      <div ref={formBox} className="w-full">
        <PasswordWayIn next={next} providers={providers} locale={locale} />
      </div>
    );
  }
  return (
    <Button
      type="button"
      variant="outline"
      onClick={() => setOpen(true)}
      className="h-10 w-full text-sm pointer-coarse:h-11"
    >
      {AUTH_WORDS[locale].withPassword}
    </Button>
  );
}
