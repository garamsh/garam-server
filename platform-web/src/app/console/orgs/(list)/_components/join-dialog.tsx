"use client";

import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@garam/design/ui/dialog";

import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { SettingsButton } from "../../../_components/settings/frame";
import { JoinByInvitationForm } from "../../_components/join-by-invitation-form";

/** Joining by an invitation link, for a person who has organizations. */
export function JoinDialog() {
  const hydrated = useHydrated();
  const t = useTranslator();
  return (
    <Dialog>
      <DialogTrigger asChild>
        <SettingsButton disabled={!hydrated}>
          {t("orgs.join.title")}
        </SettingsButton>
      </DialogTrigger>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{t("orgs.join.title")}</DialogTitle>
        </DialogHeader>
        <JoinByInvitationForm />
      </DialogContent>
    </Dialog>
  );
}
