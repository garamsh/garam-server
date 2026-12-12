"use client";

import { createProduct, type RegistrationState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** A member who may manage a product, by GRN and the name shown. */
export type ManagerChoice = { grn: string; label: string };

/** Makes a product: its name and the member who manages it (ADR-0266). */
export function NewProduct({
  org,
  members,
  locale,
}: {
  org: string;
  members: ManagerChoice[];
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("products.new")}</Button>}
      title={t("products.newTitle")}
      action={createProduct}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("products.create")}
      dismissLabel={t("products.dismiss")}
      pendingLabel={t("products.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("products.name")}</span>
            <Input name="name" required maxLength={200} autoComplete="off" />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("products.manager")}</span>
            <select
              name="manager"
              required
              defaultValue=""
              className="h-8 rounded-md border bg-background px-2"
            >
              <option value="" disabled />
              {members.map((member) => (
                <option key={member.grn} value={member.grn}>
                  {member.label}
                </option>
              ))}
            </select>
          </label>
        </div>
      )}
    </ActionDialog>
  );
}
