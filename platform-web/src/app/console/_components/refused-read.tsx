"use client";

import { Banner } from "@garam/design/components/banner";
import { useTranslator } from "@/lib/messages/locale-context";

/**
 * A read garam refused the caller, said in the one wording the console
 * uses for it, so a refusal never reads as an empty list or a missing
 * object. `subject` is what was refused, as the title names it: "this
 * organization's groups". `children` adds what the refusal leaves out.
 */
export function RefusedRead({
  subject,
  children,
}: {
  subject: string;
  children?: React.ReactNode;
}) {
  const t = useTranslator();
  return (
    <Banner tone="info" title={t("shared.cannotView", { subject })}>
      {children}
    </Banner>
  );
}
