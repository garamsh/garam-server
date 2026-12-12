"use client";

import {
  addProductItem,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** Adds an item to one process of the board. */
export function AddItem({
  org,
  process,
  locale,
}: {
  org: string;
  process: string;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="ghost" size="sm" disabled={!hydrated}>
          {t("products.addItem")}
        </Button>
      }
      title={t("products.addItem")}
      action={addProductItem}
      initialState={initialState}
      fields={{ org, process }}
      confirmLabel={t("products.itemAdd")}
      dismissLabel={t("products.itemDismiss")}
      pendingLabel={t("products.itemAdding")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("products.itemTitle")}</span>
          <Input name="title" required maxLength={200} autoComplete="off" />
        </label>
      )}
    </ActionDialog>
  );
}
