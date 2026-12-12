"use client";

import { shareDocument, type RegistrationState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/**
 * Says what the organization's members may do to a document: change it,
 * or only read it. Its author and the organization's administrators
 * decide (ADR-0277).
 */
export function ShareDocument({
  org,
  id,
  organization,
  access,
  locale,
}: {
  org: string;
  id: string;
  organization: string;
  access: "edit" | "view";
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("documents.share")}
        </Button>
      }
      title={t("documents.shareTitle")}
      action={shareDocument}
      initialState={initialState}
      fields={{ org, id }}
      confirmLabel={t("documents.save")}
      dismissLabel={t("documents.dismiss")}
      pendingLabel={t("documents.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("documents.members", { organization })}</span>
          <select
            name="access"
            defaultValue={access}
            className="h-8 rounded-md border bg-background px-2"
          >
            <option value="edit">{t("documents.access.edit")}</option>
            <option value="view">{t("documents.access.view")}</option>
          </select>
        </label>
      )}
    </ActionDialog>
  );
}
