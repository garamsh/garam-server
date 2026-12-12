"use client";

import {
  withdrawBotCreationRequest,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { useHydrated } from "@/hooks/use-hydrated";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/** Takes back a request the member has not answered. */
export function WithdrawRequest({
  org,
  request,
  locale,
}: {
  org: string;
  request: string;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("botRequests.withdraw")}
        </Button>
      }
      title={t("botRequests.withdrawTitle")}
      description={<p>{t("botRequests.withdrawBody")}</p>}
      action={withdrawBotCreationRequest}
      initialState={initialState}
      fields={{ org, request }}
      confirmLabel={t("botRequests.withdraw")}
      dismissLabel={t("botRequests.withdrawDismiss")}
      pendingLabel={t("botRequests.withdrawPending")}
      destructive
      done={(state) => state.status === "done"}
    />
  );
}
