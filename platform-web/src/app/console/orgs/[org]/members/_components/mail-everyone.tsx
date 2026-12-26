"use client";

import { MoreHorizontal } from "lucide-react";
import { useId, useRef, useState } from "react";

import { sendOrgMail, type OrgMailState } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";
import { Input } from "@garam/design/ui/input";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";
import { Label } from "@garam/design/ui/label";
import { Textarea } from "@garam/design/ui/textarea";

import { ActionDialog } from "../../../../_components/action-dialog";

const initialState: OrgMailState = { status: "idle" };

/**
 * The members' ⋯ and its "Mail everyone": one mail, a subject and a
 * message, to every member of the organization (ADR-0282). The dialog names the act on its
 * button and stays open on a refusal; garam's answer says how many
 * members it reached.
 */
export function MailEveryone({ org }: { org: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const ids = { subject: useId(), message: useId() };
  const [open, setOpen] = useState(false);
  const more = useRef<HTMLButtonElement>(null);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={more}
            type="button"
            variant="ghost"
            size="icon"
            disabled={!hydrated}
            aria-label={t("settings.members.more")}
          >
            <MoreHorizontal aria-hidden />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-max">
          <DropdownMenuItem onSelect={() => setOpen(true)}>
            {t("admin.overview.mailEveryone")}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <ActionDialog<OrgMailState>
        open={open}
        onOpenChange={setOpen}
        returnFocus={more}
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
    </>
  );
}
