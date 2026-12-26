"use client";

import { useMemo } from "react";

import type { SettingsEnv } from "@garam/design/settings/env.tsx";

import { useTranslator } from "@/lib/messages/locale-context";

/**
 * What the settings shared with the desktop ask of the console: their
 * words, which the catalogue holds under the names they ask by.
 */
export function useSettingsEnv(): SettingsEnv {
  const t = useTranslator();
  return useMemo(() => ({ t }), [t]);
}
