"use client";

import {
  setProductLimits,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/**
 * Sets the limits the organization puts on the orders its products
 * receive (ADR-0284). An empty field is no limit.
 */
export function OrderLimits({
  org,
  locale,
  perMonth,
  perPersonPerDay,
  botHoursPerMonth,
}: {
  org: string;
  locale: Locale;
  perMonth?: number;
  perPersonPerDay?: number;
  botHoursPerMonth?: number;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("products.limits.edit")}
        </Button>
      }
      title={t("products.limits.title")}
      action={setProductLimits}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("products.limits.save")}
      dismissLabel={t("products.dismiss")}
      pendingLabel={t("products.limits.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-muted-foreground">
            {t("products.limits.hint")}
          </p>
          <label className="flex flex-col gap-1">
            <span>{t("products.limits.perMonth")}</span>
            <Input
              name="ordersPerMonth"
              type="number"
              min={1}
              max={1000000}
              step={1}
              defaultValue={perMonth}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("products.limits.perPersonPerDay")}</span>
            <Input
              name="ordersPerPersonPerDay"
              type="number"
              min={1}
              max={1000000}
              step={1}
              defaultValue={perPersonPerDay}
            />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("products.limits.perBotHours")}</span>
            <Input
              name="botHoursPerMonth"
              type="number"
              min={1}
              max={1000000}
              step={1}
              defaultValue={botHoursPerMonth}
            />
          </label>
        </div>
      )}
    </ActionDialog>
  );
}
