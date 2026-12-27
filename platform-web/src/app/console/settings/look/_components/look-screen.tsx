"use client";

import { useState, useSyncExternalStore, useTransition } from "react";

import { type Language, LookSettings } from "@garam/design/settings/look.tsx";
import { useTheme } from "@/hooks/use-theme";
import { LOCALE_SYSTEM } from "@/lib/locale";
import { readLocaleChoice } from "@/lib/locale-client";
import { setLocale } from "@/lib/set-locale";
import { orElse } from "@/lib/unsent-action";

// The cookie is read again when the page is drawn anew.
const never = () => () => {};

/** The console's theme and language, both this browser's own. */
export function LookScreen() {
  const { theme, setTheme } = useTheme();
  const stored = useSyncExternalStore<Language>(
    never,
    readLocaleChoice,
    () => LOCALE_SYSTEM,
  );
  const [chosen, setChosen] = useState<Language>();
  const [, start] = useTransition();
  return (
    <LookSettings
      theme={theme}
      chooseTheme={setTheme}
      language={chosen ?? stored}
      chooseLanguage={(language) => {
        setChosen(language);
        start(() => orElse(setLocale(language), undefined));
      }}
    />
  );
}
