"use client";

import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, useMemo } from "react";

import { isConsoleScreen, type Locale } from "@/lib/locale";

import { translator, type Translate } from "./index";

const LocaleContext = createContext<Locale>("en");

/**
 * Hands the request's language to every client component below it, so a
 * shared component words itself without each page passing `locale` down
 * (ADR-0256 §2).
 */
export function LocaleProvider({
  locale,
  children,
}: {
  locale: Locale;
  children: React.ReactNode;
}) {
  return <LocaleContext value={locale}>{children}</LocaleContext>;
}

/**
 * The provider of the whole document: a console screen and an app screen
 * may be worded in different languages, and a move between them draws no
 * new document.
 */
export function PathLocaleProvider({
  app,
  console,
  children,
}: {
  app: Locale;
  console: Locale;
  children: React.ReactNode;
}) {
  const locale = isConsoleScreen(usePathname()) ? console : app;
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);
  return <LocaleProvider locale={locale}>{children}</LocaleProvider>;
}

/** The language the console is drawn in. */
export function useLocale(): Locale {
  return useContext(LocaleContext);
}

/** The words of that language, as a function of the key. */
export function useTranslator(): Translate {
  const locale = useLocale();
  return useMemo(() => translator(locale), [locale]);
}
