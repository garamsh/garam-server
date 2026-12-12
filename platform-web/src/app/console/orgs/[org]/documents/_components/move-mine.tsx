"use client";

import {
  moveOwnDocuments,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/**
 * Files every document the caller made in the folder the page shows, or
 * at the top (mockup 8 ODocs, "Move mine here"). Documents others made
 * stay where they are (ADR-0277).
 */
export function MoveMine({
  org,
  folder,
  name,
  locale,
}: {
  org: string;
  /** The folder's identifier; empty for the top. */
  folder: string;
  /** What the folder is called, or what the top is. */
  name: string;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("documents.moveMine")}
        </Button>
      }
      title={t("documents.moveMineTitle", { folder: name })}
      action={moveOwnDocuments}
      initialState={initialState}
      fields={{ org, folder }}
      confirmLabel={t("documents.move")}
      dismissLabel={t("documents.dismiss")}
      pendingLabel={t("documents.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <p className="text-sm text-muted-foreground">
          {t("documents.moveMineBody", { folder: name })}
        </p>
      )}
    </ActionDialog>
  );
}
