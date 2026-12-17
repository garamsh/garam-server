"use client";

import { useTranslator } from "@/lib/messages/locale-context";

/**
 * The unreachable-API notice as a console page shows it: a region that
 * announces itself, under the `h1` the page's `PageHeader` already
 * holds. `subject` names the data the page cannot show.
 */
export function ApiUnreachable({ subject }: { subject: string }) {
  const t = useTranslator();
  return (
    <section role="alert" className="flex flex-col gap-1">
      <h2 className="font-heading text-lg font-semibold">
        {t("shared.apiUnreachableTitle")}
      </h2>
      <p className="text-sm text-muted-foreground">
        {t("shared.apiUnreachableBody", { subject })}
      </p>
    </section>
  );
}
