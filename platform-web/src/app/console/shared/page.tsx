import { Share2 } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { LocalTime } from "@/components/local-time";
import { lookupSharedWithMe } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../_components/api-unreachable";
import { EmptyState } from "../_components/empty-state";
import { PageHeader } from "../_components/page-header";

/** Head metadata for the shared pages route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("shell.menu.documents") };
}

/**
 * The pages shared with the signed-in person (ADR-0299): organizations'
 * pages and personal pages' copies, the latest shared first, each with
 * who shared it and whether they may edit it.
 */
export default async function SharedWithMePage() {
  const locale = await readLocale();
  const t = translator(locale);
  const read = await lookupSharedWithMe();
  const header = <PageHeader title={t("shell.menu.documents")} />;
  if (read.status !== "ok") {
    return (
      <div className="flex flex-col gap-6">
        {header}
        <ApiUnreachable subject={t("cowork.sharedWithMe.subject")} />
      </div>
    );
  }
  const pages = read.data.pages;
  return (
    <div className="flex flex-col gap-6">
      {header}
      {pages.length === 0 ? (
        <EmptyState icon={Share2} title={t("cowork.sharedWithMe.none")} />
      ) : (
        <ul className="flex flex-col divide-y rounded-lg border">
          {pages.map((page) => (
            <li key={page.share} className="flex flex-col gap-1 p-4">
              <Link
                href={`/console/documents/${encodeURIComponent(page.share)}`}
                className="font-medium underline-offset-4 hover:underline"
              >
                {page.name}
              </Link>
              <p className="flex flex-wrap gap-x-3 text-sm text-muted-foreground">
                <span>
                  {page.kind === "node"
                    ? t("cowork.shared.fromOrg", { org: page.orgName ?? "" })
                    : t("cowork.shared.fromPerson", {
                        name: page.ownerName || page.owner,
                      })}
                </span>
                <span>{t(`cowork.share.${page.role}`)}</span>
                <LocalTime value={page.changedAt} locale={locale} />
              </p>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
