"use client";

import { useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  reissueInstanceToken,
  type InstanceConnection,
  type ReissueInstanceTokenState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../../../../../../_components/action-dialog";
import { RegistrationToken } from "../../../_components/registration-token";

const initialState: ReissueInstanceTokenState = { status: "idle" };

/**
 * Answers the instance a new registration token, shown once. The old
 * token is spent at once, and the keys the instance holds are withdrawn
 * when its connector registers with the new one (ADR-0184 decision 7),
 * so the dialog says that before it asks.
 */
export function ReissueTokenForm({
  org,
  installation,
  instance,
  name,
}: {
  org: string;
  installation: string;
  instance: string;
  name: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  const [issued, setIssued] = useState<{
    token: string;
    expiresAt: string;
    connection?: InstanceConnection;
  } | null>(null);

  return (
    <>
      <ActionDialog
        trigger={
          <Button variant="outline" disabled={!hydrated}>
            {t("apps.reissue.trigger")}
          </Button>
        }
        title={t("apps.reissue.title")}
        description={
          <>
            <p>{t("apps.reissue.stops", { name })}</p>
            <p>{t("apps.reissue.once")}</p>
          </>
        }
        action={reissueInstanceToken}
        initialState={initialState}
        fields={{ org, installation, instance }}
        confirmLabel={t("apps.reissue.confirm")}
        pendingLabel={t("apps.reissue.pending")}
        done={(state) => state.status === "reissued"}
        onAnswer={(state) =>
          setIssued(
            state.status === "reissued"
              ? {
                  token: state.registrationToken,
                  expiresAt: state.expiresAt,
                  connection: state.connection,
                }
              : null,
          )
        }
      />
      <RegistrationToken
        name={name}
        token={issued?.token ?? null}
        expiresAt={issued?.expiresAt}
        connection={issued?.connection}
        onDone={() => setIssued(null)}
      />
    </>
  );
}
