"use client";

import { createContext, useContext, useMemo } from "react";

import type { Locale } from "@/lib/locale";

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

/** The language the console is drawn in. */
export function useLocale(): Locale {
  return useContext(LocaleContext);
}

/** The words of that language, as a function of the key. */
export function useTranslator(): Translate {
  const locale = useLocale();
  return useMemo(() => translator(locale), [locale]);
}
