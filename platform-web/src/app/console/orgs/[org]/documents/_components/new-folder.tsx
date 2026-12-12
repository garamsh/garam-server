"use client";

import {
  createDocumentFolder,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** Makes a folder for the organization's documents (ADR-0277). */
export function NewFolder({ org, locale }: { org: string; locale: Locale }) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("documents.newFolder")}
        </Button>
      }
      title={t("documents.newFolder")}
      action={createDocumentFolder}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("documents.make")}
      dismissLabel={t("documents.dismiss")}
      pendingLabel={t("documents.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("documents.folderName")}</span>
          <Input name="name" required maxLength={200} autoComplete="off" />
        </label>
      )}
    </ActionDialog>
  );
}
