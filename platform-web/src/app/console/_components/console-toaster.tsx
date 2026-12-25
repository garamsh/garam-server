"use client";

import type { ReactNode } from "react";

import { Toaster } from "@garam/design/ui/toast";
import { useTranslator } from "@/lib/messages/locale-context";

/** Where every notice of the console stands. */
export function ConsoleToaster({ children }: { children: ReactNode }) {
  const t = useTranslator();
  return (
    <Toaster label={t("toast.region")} closeLabel={t("toast.close")}>
      {children}
    </Toaster>
  );
}
