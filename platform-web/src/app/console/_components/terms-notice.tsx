"use client";

import { useState } from "react";
import { usePathname } from "next/navigation";
import { XIcon } from "lucide-react";

import { Button } from "@garam/design/ui/button";

import { TERMS_CLOSED_COOKIE } from "@/lib/terms-change";

const CLOSED_SECONDS = 60 * 60 * 24 * 365;

// The console's first screens: the list of organizations, one's home,
// and its chat, where a home with nothing on it opens.
const FIRST_SCREEN = /^\/console\/(chat|orgs(\/[^/]+(\/chat)?)?)$/;

/**
 * The notice until it is closed: in the menu above Settings, and on a
 * phone, where the menu is behind a button, at the top of a first
 * screen.
 */
export function TermsNotice({
  place,
  notice,
  text,
  links,
  close,
}: {
  place: "menu" | "top";
  notice: string;
  text: string;
  links: { href: string; label: string }[];
  close: string;
}) {
  const [closed, setClosed] = useState(false);
  const path = usePathname();
  if (closed || (place === "top" && !FIRST_SCREEN.test(path))) return null;
  return (
    <div
      {...(place === "top" ? { "data-terms-line": true } : {})}
      className={
        place === "top"
          ? "flex items-start gap-2 border-b bg-muted px-4 py-1.5 md:hidden"
          : "mb-2 flex items-start gap-1 rounded-lg border bg-card py-1 pr-1 pl-3 max-md:hidden"
      }
    >
      <p className="min-w-0 flex-1 py-1 text-sm break-keep">
        <span className="mr-3">{text}</span>
        {links.map((link) => (
          <a
            key={link.href}
            href={link.href}
            className="mr-3 inline-block underline underline-offset-4"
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
          document.cookie = `${TERMS_CLOSED_COOKIE}=${notice}; Path=/console; Max-Age=${CLOSED_SECONDS}; SameSite=Lax`;
          setClosed(true);
        }}
      >
        <XIcon aria-hidden />
      </Button>
    </div>
  );
}
