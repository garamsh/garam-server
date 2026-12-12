"use client";

import {
  changeDocument,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: RegistrationState = { status: "idle" };

/**
 * Changes a document's title, description and text. What is written
 * goes over the version the dialog was drawn from, so the platform
 * merges it into what others wrote since, and refuses it, saying so,
 * where the same place changed (ADR-0277).
 */
export function EditDocument({
  org,
  id,
  version,
  title,
  description,
  content,
  locale,
}: {
  org: string;
  id: string;
  version: number;
  title: string;
  description: string;
  content: string;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("documents.edit")}</Button>}
      title={t("documents.editTitle")}
      action={changeDocument}
      initialState={initialState}
      fields={{ org, id, version }}
      confirmLabel={t("documents.save")}
      dismissLabel={t("documents.dismiss")}
      pendingLabel={t("documents.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("documents.titleLabel")}</span>
            <Input
              name="title"
              required
              maxLength={200}
              defaultValue={title}
              autoComplete="off"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("documents.description")}</span>
            <Input
              name="description"
              maxLength={1000}
              defaultValue={description}
              autoComplete="off"
            />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("documents.content")}</span>
            <Textarea
              name="content"
              rows={12}
              maxLength={131072}
              defaultValue={content}
            />
          </label>
        </div>
      )}
    </ActionDialog>
  );
}
