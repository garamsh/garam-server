"use client";

import { sayToOrderer, type RegistrationState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** Writes to the orderer of a received order, as the maker. */
export function SayToOrderer({
  org,
  order,
  locale,
}: {
  org: string;
  order: string;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("products.orders.reply")}
        </Button>
      }
      title={t("products.orders.reply")}
      action={sayToOrderer}
      initialState={initialState}
      fields={{ org, order }}
      confirmLabel={t("products.orders.replySend")}
      dismissLabel={t("products.orders.replyDismiss")}
      pendingLabel={t("products.orders.replySending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("products.orders.replyBody")}</span>
          <Textarea name="body" required maxLength={10000} />
        </label>
      )}
    </ActionDialog>
  );
}
