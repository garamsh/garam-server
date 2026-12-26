"use client";

import { useSyncExternalStore } from "react";

import { isOffered, setOffered, subscribeOffer } from "@/lib/stale-tab";
import { useTranslator } from "@/lib/messages/locale-context";
import { Toast, Toaster } from "@garam/design/ui/toast";

/** Offers the version the server now runs (`lib/stale-tab.ts`). */
export function NewVersion() {
  const t = useTranslator();
  const offered = useSyncExternalStore(subscribeOffer, isOffered, () => false);
  if (!offered) return null;
  return (
    <Toaster label={t("toast.region")} closeLabel={t("toast.close")}>
      <Toast
        title={t("shared.newVersion")}
        action={{
          label: t("shared.reload"),
          run: () => window.location.reload(),
        }}
        close={() => setOffered(false)}
      />
    </Toaster>
  );
}
