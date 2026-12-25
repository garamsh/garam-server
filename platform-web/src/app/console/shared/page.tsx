import type { Metadata } from "next";

import { lookupSharedWithMe } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../_components/api-unreachable";
import { ScreenPage } from "../_components/screen-page";
import { SharedDocuments } from "./shared-documents";

/** Head metadata for the shared pages route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("shell.menu.documents") };
}

/**
 * The pages shared with the signed-in person (ADR-0299): organizations'
 * pages and personal pages' copies, the latest shared first, each with
 * whose it is and when it changed.
 */
export default async function SharedWithMePage() {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const read = await lookupSharedWithMe();
  if (read.status !== "ok") {
    return (
      <ScreenPage title={t("shell.menu.documents")}>
        <ApiUnreachable subject={t("cowork.sharedWithMe.subject")} />
      </ScreenPage>
    );
  }
  return (
    <div data-fill className="flex min-h-0 flex-1 flex-col">
      <SharedDocuments
        rows={read.data.pages.map((page) => ({
          share: page.share,
          title: page.name,
          who:
            page.kind === "node"
              ? (page.orgName ?? "")
              : page.ownerName || t("people.formerMember"),
          at: page.changedAt,
        }))}
        now={new Date().toISOString()}
        timeZone={timeZone}
      />
    </div>
  );
}
