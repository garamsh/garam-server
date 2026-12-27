"use client";

import { usePathname } from "next/navigation";

import { Button } from "@garam/design/ui/button";

import {
  LANGUAGE_PAGES,
  languageAddress,
  namedAddress,
  type Locale,
} from "@/lib/locale";

/**
 * The one link to this page in the other language. It loads the page
 * anew, since a navigation inside the app keeps the header and
 * `<html lang>` of the language it leaves. The page is read from the
 * path without its prefix, which the server and the browser see the
 * same, though only the browser sees the prefix.
 */
export function LanguageSwitch({ locale }: { locale: Locale }) {
  const pathname = usePathname() ?? "/";
  const page =
    namedAddress(pathname)?.page ??
    LANGUAGE_PAGES.find((known) => known === pathname) ??
    "/";
  const other = locale === "ko" ? "en" : "ko";
  return (
    <Button
      asChild
      variant="ghost"
      className="ml-auto h-9 px-3 text-sm max-sm:h-11 pointer-coarse:h-11"
    >
      <a href={languageAddress(page, other)} hrefLang={other} lang={other}>
        {other === "ko" ? "한국어" : "English"}
      </a>
    </Button>
  );
}
