"use client";

import { useState } from "react";
import { XIcon } from "lucide-react";

import { Button } from "@garam/design/ui/button";

import { TERMS_CLOSED_COOKIE } from "@/lib/terms-change";

const CLOSED_SECONDS = 60 * 60 * 24 * 365;

/** The line at the top of the console's body, until it is closed. */
export function TermsNotice({
  date,
  text,
  links,
  close,
}: {
  date: string;
  text: string;
  links: { href: string; label: string }[];
  close: string;
}) {
  const [closed, setClosed] = useState(false);
  if (closed) return null;
  return (
    <div
      data-terms-line
      className="flex items-start gap-2 border-b bg-muted px-4 py-1.5 md:px-10"
    >
      <p className="min-w-0 flex-1 py-1 text-sm break-keep">
        {text}
        {links.map((link) => (
          <a
            key={link.href}
            href={link.href}
            className="ml-3 inline-block underline underline-offset-4"
          >
            {link.label}
          </a>
        ))}
      </p>
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={close}
        onClick={() => {
          document.cookie = `${TERMS_CLOSED_COOKIE}=${date}; Path=/console; Max-Age=${CLOSED_SECONDS}; SameSite=Lax`;
          setClosed(true);
        }}
      >
        <XIcon aria-hidden />
      </Button>
    </div>
  );
}
