"use client";

import { useTranslator } from "@/lib/messages/locale-context";

/** The heading of a bot's mail, with whether it is on beside it. */
export function MailHead({ children }: { children?: React.ReactNode }) {
  const t = useTranslator();
  return (
    <div className="flex items-center justify-between gap-3">
      <h3 id="bot-mail-title" className="font-medium">
        {t("botMail.title")}
      </h3>
      {children}
    </div>
  );
}
