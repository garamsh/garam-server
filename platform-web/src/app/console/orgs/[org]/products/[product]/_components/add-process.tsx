"use client";

import {
  addProductProcess,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** Adds a process to the board: its name, its owner and what follows it. */
export function AddProcess({
  org,
  product,
  members,
  processes,
  locale,
}: {
  org: string;
  product: string;
  members: { grn: string; label: string }[];
  processes: { id: string; name: string }[];
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("products.addProcess")}
        </Button>
      }
      title={t("products.processTitle")}
      action={addProductProcess}
      initialState={initialState}
      fields={{ org, product }}
      confirmLabel={t("products.processAdd")}
      dismissLabel={t("products.itemDismiss")}
      pendingLabel={t("products.processAdding")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("products.processName")}</span>
            <Input name="name" required maxLength={200} autoComplete="off" />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("products.processOwner")}</span>
            <select
              name="owner"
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
          {processes.length > 0 && (
            <fieldset className="flex flex-col gap-1">
              <legend>{t("products.processNext")}</legend>
              {processes.map((process) => (
                <label key={process.id} className="flex items-center gap-2">
                  <input type="checkbox" name="next" value={process.id} />
                  <span>{process.name}</span>
                </label>
              ))}
            </fieldset>
          )}
        </div>
      )}
    </ActionDialog>
  );
}
