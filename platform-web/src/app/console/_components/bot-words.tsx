"use client";

import { type ReactNode, useMemo } from "react";

import { useTranslator } from "@/lib/messages/locale-context";
import { BotsProvider } from "@garam/design/bots/env.tsx";

/** The words the shared bot screens draw, from the console's catalogue. */
export function BotWords({ children }: { children: ReactNode }) {
  const t = useTranslator();
  const env = useMemo(() => ({ t }), [t]);
  return <BotsProvider env={env}>{children}</BotsProvider>;
}
