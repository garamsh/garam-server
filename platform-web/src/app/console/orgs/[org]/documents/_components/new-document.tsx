"use client";

import {
  createDocument,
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

/** A folder of the organization, by identifier and name. */
export type FolderChoice = { id: string; name: string };

const SELECT = "h-8 rounded-md border bg-background px-2";

/**
 * Writes a document: its title, format, folder and content (ADR-0277).
 * The folder the page shows is the one a new document goes into.
 */
export function NewDocument({
  org,
  folders,
  folder,
  locale,
}: {
  org: string;
  folders: FolderChoice[];
  folder: string;
  locale: Locale;
}) {
  const hydrated = useHydrated();
  const t = translator(locale);
  return (
    <ActionDialog
      trigger={
        <Button disabled={!hydrated}>{t("documents.newDocument")}</Button>
      }
      title={t("documents.newDocument")}
      action={createDocument}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("documents.create")}
      dismissLabel={t("documents.dismiss")}
      pendingLabel={t("documents.pending")}
      done={(state) => state.status === "done"}
    >
      {() => (
        <div className="flex flex-col gap-3">
          <label className="flex flex-col gap-1">
            <span>{t("documents.titleLabel")}</span>
            <Input name="title" required maxLength={200} autoComplete="off" />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("documents.format")}</span>
            <select name="format" defaultValue="md" className={SELECT}>
              {(["md", "txt", "html"] as const).map((format) => (
                <option key={format} value={format}>
                  {t(`documents.format.${format}`)}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("documents.folder")}</span>
            <select
              name="folder"
              defaultValue={folders.some((f) => f.id === folder) ? folder : ""}
              className={SELECT}
            >
              <option value="">{t("documents.top")}</option>
              {folders.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.name}
                </option>
              ))}
            </select>
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("documents.description")}</span>
            <Input name="description" maxLength={1000} autoComplete="off" />
          </label>
          <label className="flex flex-col gap-1">
            <span>{t("documents.content")}</span>
            <Textarea name="content" rows={8} maxLength={131072} />
          </label>
        </div>
      )}
    </ActionDialog>
  );
}
