import type { Metadata } from "next";

import { Button } from "@garam/design/ui/button";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { siteUrl } from "@/lib/site-url";

import { PageHeader } from "../_components/page-header";

export async function generateMetadata(): Promise<Metadata> {
  return {
    title: `${translator(await readLocale())("console.inApp.title")} — garam`,
  };
}

/**
 * What a removed screen's address answers (garam ADR-0476 decision 4),
 * with the way to get the app. No address leads here yet.
 */
export default async function InAppPage() {
  const t = translator(await readLocale());
  return (
    <div className="flex flex-col items-start gap-6">
      <PageHeader title={t("console.inApp.title")} />
      <Button asChild>
        <a href={siteUrl("/download")}>{t("console.inApp.download")}</a>
      </Button>
    </div>
  );
}
