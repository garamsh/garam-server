"use client";

import Link from "next/link";

import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { MarkMissing } from "./missing-page";

/**
 * What a console page that does not exist shows, on the page grid like
 * any other page. An organization or entry the caller cannot see
 * answers the same as one that does not exist (ADR-0011), so the copy
 * names both.
 */
export function NotFoundBlock() {
  const t = useTranslator();
  return (
    <section
      aria-labelledby="console-not-found-title"
      className="flex max-w-lg flex-col items-start gap-4"
    >
      <MarkMissing />
      <p className="font-mono text-xs text-muted-foreground">404</p>
      <div className="flex flex-col gap-1.5">
        <h1 id="console-not-found-title" className="text-2xl tracking-tight">
          {t("shared.notFoundTitle")}
        </h1>
        <p className="text-muted-foreground">{t("shared.notFoundBody")}</p>
      </div>
      <Button asChild variant="outline">
        <Link href="/console/orgs">{t("shared.yourOrganizations")}</Link>
      </Button>
    </section>
  );
}
