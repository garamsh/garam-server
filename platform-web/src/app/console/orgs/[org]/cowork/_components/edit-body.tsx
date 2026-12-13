"use client";

import {
  changeCoworkBody,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../../../../_components/action-dialog";

const idle: RegistrationState = { status: "idle" };

/**
 * Changes a node's markdown body. What is written goes over the version
 * the dialog was drawn from, so the platform merges it into what others
 * wrote since, and refuses it, saying so, where the same place changed
 * (ADR-0287).
 */
export function EditBody({
  org,
  id,
  name,
  version,
  body,
}: {
  org: string;
  id: string;
  name: string;
  version: number;
  body: string;
}) {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("cowork.edit")}</Button>}
      title={name}
      action={changeCoworkBody}
      initialState={idle}
      fields={{ org, id, version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("cowork.body")}</span>
          <Textarea
            name="body"
            rows={14}
            maxLength={131072}
            defaultValue={body}
          />
        </label>
      )}
    </ActionDialog>
  );
}
