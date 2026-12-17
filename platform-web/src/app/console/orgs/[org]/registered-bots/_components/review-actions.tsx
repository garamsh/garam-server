"use client";

import {
  approveBotRegistration,
  endBotRegistration,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { useHydrated } from "@/hooks/use-hydrated";
import { Button } from "@garam/design/ui/button";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/**
 * What an administrator does with one registration: accept the SOUL
 * version read on the page, refuse an open request, or end an active
 * registration. None of it turns on where the bot runs. Its owner, who
 * decides nothing for the organization, ends an active one (ADR-0309).
 */
export function ReviewActions({
  org,
  bot,
  state,
  soulVersion,
  decides,
  locale,
}: {
  org: string;
  bot: string;
  state: "requested" | "invited" | "active";
  soulVersion: number | undefined;
  /** False for the owner, who may only end an active registration. */
  decides: boolean;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  const fields = { org, bot };
  return (
    <div className="flex flex-wrap gap-2">
      {decides && state === "requested" && soulVersion !== undefined && (
        <ActionDialog
          trigger={
            <Button disabled={!hydrated}>{t("registeredBots.accept")}</Button>
          }
          title={t("registeredBots.acceptTitle")}
          description={
            <p>{t("registeredBots.acceptBody", { version: soulVersion })}</p>
          }
          action={approveBotRegistration}
          initialState={initialState}
          fields={{ ...fields, soulVersion }}
          confirmLabel={t("registeredBots.accept")}
          dismissLabel={t("registeredBots.acceptDismiss")}
          pendingLabel={t("registeredBots.acceptPending")}
          done={(next) => next.status === "done"}
        />
      )}
      {decides && state !== "active" && (
        <ActionDialog
          trigger={
            <Button variant="outline" disabled={!hydrated}>
              {t("registeredBots.refuse")}
            </Button>
          }
          title={t("registeredBots.refuseTitle")}
          description={<p>{t("registeredBots.refuseBody")}</p>}
          action={endBotRegistration}
          initialState={initialState}
          fields={fields}
          confirmLabel={t("registeredBots.refuse")}
          dismissLabel={t("registeredBots.refuseDismiss")}
          pendingLabel={t("registeredBots.refusePending")}
          destructive
          done={(next) => next.status === "done"}
        />
      )}
      {state === "active" && (
        <ActionDialog
          trigger={
            <Button variant="outline" disabled={!hydrated}>
              {t("registeredBots.end")}
            </Button>
          }
          title={t("registeredBots.endTitle")}
          description={
            <p>
              {decides
                ? t("registeredBots.endBody")
                : t("registeredBots.endOwnBody")}
            </p>
          }
          action={endBotRegistration}
          initialState={initialState}
          fields={fields}
          confirmLabel={t("registeredBots.end")}
          dismissLabel={t("registeredBots.endDismiss")}
          pendingLabel={t("registeredBots.endPending")}
          destructive
          done={(next) => next.status === "done"}
        />
      )}
    </div>
  );
}
