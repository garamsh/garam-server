"use client";

import { useSyncExternalStore } from "react";

import {
  isOffered,
  setOffered,
  subscribeOffer,
  unsavedWords,
} from "@/lib/stale-tab";
import { useTranslator } from "@/lib/messages/locale-context";
import { Toast, Toaster } from "@garam/design/ui/toast";

/**
 * Offers the version the server now runs (`lib/stale-tab.ts`). Where a
 * load would lose writing, it offers to copy the words first, and the
 * load once they are copied.
 */
export function NewVersion() {
  const t = useTranslator();
  const offered = useSyncExternalStore(
    subscribeOffer,
    isOffered,
    () => false as const,
  );
  if (!offered) return null;
  return (
    <Toaster label={t("toast.region")} closeLabel={t("toast.close")}>
      <Toast
        title={t(
          offered === "unsaved"
            ? "shared.newVersionUnsaved"
            : "shared.newVersion",
        )}
        action={
          offered === "unsaved"
            ? {
                label: t("shared.copy"),
                run: () =>
                  void navigator.clipboard.writeText(unsavedWords()).then(
                    () => setOffered("version"),
                    // Unwritten, the words are still to be copied.
                    () => {},
                  ),
              }
            : {
                label: t("shared.reload"),
                run: () => window.location.reload(),
              }
        }
        close={() => setOffered(false)}
      />
    </Toaster>
  );
}
