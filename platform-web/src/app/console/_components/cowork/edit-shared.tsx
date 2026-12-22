"use client";

import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";
import { useState } from "react";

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
 * version it was written from: an organization's page merges it, and a
 * personal page's copy refuses it where it changed since (ADR-0299). The
 * field follows the page until the person writes in it, and what they
 * wrote stays through a later version or the loss of their right.
 */
export function EditShared({
  share,
  name,
  version,
  body,
  mayEdit,
  merges,
}: {
  share: string;
  name: string;
  version: number;
  body: string;
  mayEdit: boolean;
  /** Whether a save over an earlier version is merged. */
  merges: boolean;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [written, setWritten] = useState<{ text: string; over: number }>();
  return (
    <ActionDialog
      trigger={
        mayEdit ? (
          <Button disabled={!hydrated}>{t("cowork.edit")}</Button>
        ) : undefined
      }
      title={name}
      action={changeSharedPage}
      initialState={idle}
      fields={{ share, version: written?.over ?? version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
      blocked={!mayEdit}
      onOpen={() => setWritten(undefined)}
    >
      {() => (
        <>
          <label className="flex flex-col gap-1">
            <span>{t("cowork.body")}</span>
            <Textarea
              name="body"
              rows={14}
              maxLength={131072}
              value={written?.text ?? body}
              onChange={(e) => {
                const text = e.target.value;
                setWritten((was) => ({ text, over: was?.over ?? version }));
              }}
            />
          </label>
          {(!mayEdit || (!merges && written && written.over !== version)) && (
            <p role="alert" className="text-sm text-destructive">
              {t(mayEdit ? "cowork.shared.moved" : "cowork.shared.noEdit")}
            </p>
          )}
        </>
      )}
    </ActionDialog>
  );
}
