"use client";

import {
  askChanges,
  sayInOrder,
  withdrawOrder,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** Writes to the maker of an order. */
export function SayInOrder({ order, maker }: { order: string; maker: string }) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("store.order.message", { maker })}
        </Button>
      }
      title={t("store.order.message", { maker })}
      action={sayInOrder}
      initialState={initialState}
      fields={{ order }}
      confirmLabel={t("store.order.say")}
      dismissLabel={t("store.order.cancel")}
      pendingLabel={t("store.order.saying")}
      done={(state) => state.status === "done"}
    >
      {() => <Textarea name="body" required maxLength={10000} />}
    </ActionDialog>
  );
}

/** Asks the maker to change what was delivered. */
export function AskChanges({ order }: { order: string }) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("store.order.askChanges")}
        </Button>
      }
      title={t("store.order.askChanges")}
      action={askChanges}
      initialState={initialState}
      fields={{ order }}
      confirmLabel={t("store.order.changesSend")}
      dismissLabel={t("store.order.cancel")}
      pendingLabel={t("store.order.changesSending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("store.order.changesBody")}</span>
          <Textarea name="body" required maxLength={10000} />
        </label>
      )}
    </ActionDialog>
  );
}

/** Withdraws an open order. */
export function WithdrawOrder({ order }: { order: string }) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("store.order.withdraw")}
        </Button>
      }
      title={t("store.order.withdrawTitle")}
      action={withdrawOrder}
      initialState={initialState}
      fields={{ order }}
      confirmLabel={t("store.order.withdraw")}
      dismissLabel={t("store.order.keep")}
      pendingLabel={t("store.order.withdrawing")}
      done={(state) => state.status === "done"}
    />
  );
}
