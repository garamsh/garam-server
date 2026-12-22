"use client";

import { Button } from "@garam/design/ui/button";
import {
  grantInstallationBotHosting,
  withdrawInstallationBotHosting,
  type InstallationBotHostingState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../_components/action-dialog";

const initialState: InstallationBotHostingState = { status: "idle" };

/**
 * Grants or withdraws the installation's bot hosting (ADR-0192 decision
 * 10), a separate act from installing. Granting is offered only where
 * the app asks to host bots; withdrawing says first that the
 * installation's live bot tokens are revoked and its existing
 * declarations stay.
 */
export function BotHostingControl({
  org,
  installation,
  name,
  granted,
}: {
  org: string;
  installation: string;
  name: string;
  granted: boolean;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const fields = { org, installation };

  return granted ? (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("apps.hosting.withdraw")}
        </Button>
      }
      title={t("apps.hosting.withdrawTitle", { name })}
      description={
        <>
          <p>{t("apps.hosting.withdrawTokens")}</p>
          <p>{t("apps.hosting.withdrawStay")}</p>
        </>
      }
      action={withdrawInstallationBotHosting}
      initialState={initialState}
      fields={fields}
      confirmLabel={t("apps.hosting.withdraw")}
      pendingLabel={t("apps.hosting.withdrawing")}
      destructive
      done={(state) => state.status === "withdrawn"}
    />
  ) : (
    <ActionDialog
      trigger={
        <Button variant="outline" size="sm" disabled={!hydrated}>
          {t("apps.hosting.grant")}
        </Button>
      }
      title={t("apps.hosting.grantTitle", { name })}
      description={<p>{t("apps.hosting.grantBody")}</p>}
      action={grantInstallationBotHosting}
      initialState={initialState}
      fields={fields}
      confirmLabel={t("apps.hosting.grant")}
      pendingLabel={t("apps.hosting.granting")}
      done={(state) => state.status === "granted"}
    />
  );
}
