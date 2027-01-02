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
  texts,
  links,
  close,
}: {
  place: "menu" | "top";
  notice: string;
  texts: string[];
  links: { href: string; label: string }[];
  close: string;
}) {
  const [closed, setClosed] = useState(false);
  const path = usePathname();
  if (closed || (place === "top" && !FIRST_SCREEN.test(path))) return null;
  return (
    <div
      {...(place === "top" ? { "data-top-line": true } : {})}
      className={
        place === "top"
          ? "mx-4 mt-5 flex items-start gap-1 rounded-lg border py-3 pr-2 pl-3.5 text-sidebar-foreground md:hidden"
          : "mx-2 mb-2 flex items-start gap-1.5 rounded-lg border py-2.5 pr-1.5 pl-3 text-xs leading-normal max-md:hidden"
      }
    >
      <div
        className={`min-w-0 flex-1 break-keep ${place === "top" ? "text-sm" : ""}`}
      >
        {texts.map((text) => (
          <p key={text}>{text}</p>
        ))}
        <p className="mt-1 flex flex-wrap gap-x-3 gap-y-2">
          {links.map((link) => (
            <a
              key={link.href}
              href={link.href}
              className="text-foreground underline underline-offset-4"
            >
              {link.label}
            </a>
          ))}
        </p>
      </div>
      <Button
        variant="ghost"
        size={place === "top" ? "icon-sm" : "icon-xs"}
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
