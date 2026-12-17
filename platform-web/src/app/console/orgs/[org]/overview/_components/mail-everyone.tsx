"use client";

import { useId } from "react";

import { sendOrgMail, type OrgMailState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import { Label } from "@garam/design/ui/label";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: OrgMailState = { status: "idle" };

/**
 * Admin's "Mail everyone": one mail, a subject and a message, to every
 * member of the organization (ADR-0282). The dialog names the act on its
 * button and stays open on a refusal; garam's answer says how many
 * members it reached.
 */
export function MailEveryone({ org }: { org: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const ids = { subject: useId(), message: useId() };
  return (
    <ActionDialog<OrgMailState>
      trigger={
        <Button variant="outline" disabled={!hydrated}>
          {t("admin.overview.mailEveryone")}
        </Button>
      }
      title={t("admin.overview.mailTitle")}
      description={<p>{t("admin.overview.mailBody")}</p>}
      action={sendOrgMail}
      initialState={initialState}
      fields={{ org }}
      confirmLabel={t("admin.overview.mailSend")}
      dismissLabel={t("admin.overview.mailDismiss")}
      pendingLabel={t("admin.overview.mailSending")}
      done={(state) => state.status === "done"}
      outcome={(state) =>
        state.status === "done"
          ? t("admin.overview.mailSent", { count: state.recipients })
          : null
      }
    >
      {() => (
        <div className="flex flex-col gap-4">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={ids.subject}>
              {t("admin.overview.mailSubject")}
            </Label>
            <Input
              id={ids.subject}
              name="subject"
              required
              maxLength={200}
              autoComplete="off"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={ids.message}>
              {t("admin.overview.mailMessage")}
            </Label>
            <Textarea
              id={ids.message}
              name="body"
              required
              maxLength={32768}
              rows={6}
            />
          </div>
        </div>
      )}
    </ActionDialog>
  );
}
