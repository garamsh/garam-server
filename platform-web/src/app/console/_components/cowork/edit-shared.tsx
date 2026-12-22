"use client";

import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";

import {
  changeSharedPage,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../action-dialog";

const idle: RegistrationState = { status: "idle" };
const done = (state: RegistrationState) => state.status === "done";

/**
 * Changes the body of a page shared with the person to edit, over the
 * version it was drawn from: an organization's page merges it, and a
 * personal page's copy refuses it where it changed since (ADR-0299).
 */
export function EditShared({
  share,
  name,
  version,
  body,
}: {
  share: string;
  name: string;
  version: number;
  body: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("cowork.edit")}</Button>}
      title={name}
      action={changeSharedPage}
      initialState={idle}
      fields={{ share, version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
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
