"use client";

import type { PersonalBot } from "@/features/orgs";
import {
  deletePersonalBot,
  type DeletePersonalBotState,
} from "@/features/orgs/actions";
import { slugFromGrn } from "@/lib/grn";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../../_components/action-dialog";

/**
 * Asks before a bot's record is deleted, saying which bot it is: two of
 * one name, or of PCs of one name, differ in when they were registered.
 */
export function DeleteBot({
  bot,
  close,
  deleted,
}: {
  bot: PersonalBot;
  close: () => void;
  deleted: () => void;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const registered = new Intl.DateTimeFormat(locale, {
    dateStyle: "long",
    timeStyle: "medium",
  }).format(new Date(bot.createdAt));
  const facts = [
    [t("shell.mybots.name"), bot.displayName ?? bot.name],
    ...(bot.pcName ? [[t("shell.mybots.pc"), bot.pcName]] : []),
    [t("shell.mybots.registered"), registered],
  ];
  return (
    <ActionDialog<DeletePersonalBotState>
      open
      onOpenChange={(open) => !open && close()}
      title={t("shell.mybots.deleteTitle")}
      description={
        <>
          <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1">
            {facts.map(([label, value]) => (
              <div key={label} className="contents">
                <dt>{label}</dt>
                <dd className="wrap-anywhere text-foreground">{value}</dd>
              </div>
            ))}
          </dl>
          <p>{t("shell.mybots.deleteLine")}</p>
        </>
      }
      action={deletePersonalBot}
      initialState={{ status: "idle" }}
      fields={{ bot: slugFromGrn(bot.grn), ...(bot.pc && { pc: bot.pc }) }}
      confirmLabel={t("shell.mybots.delete")}
      pendingLabel={t("shell.mybots.deleting")}
      destructive
      done={(state) => state.status === "done"}
      onAnswer={(state) => state.status === "done" && deleted()}
    />
  );
}
