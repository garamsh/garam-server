import type { Metadata } from "next";

import { LocalTime } from "@/components/local-time";
import Link from "next/link";

import { lookupMyOrgMail, OrgMailLimit, slugFromGrn } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Banner } from "@garam/design/components/banner";

import { ListPage } from "../../../_components/templates/list-page";

/** Head metadata for the mail route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgMail.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams?: Promise<{ before?: string; beforeId?: string }>;
};

/**
 * The mail an administrator sent to every member of the organization
 * (ADR-0282), newest first. Any member reads their own; it asks for no
 * permission and takes no reply. A list garam did not answer is said,
 * never shown as empty.
 */
export default async function OrgMailPage({ params, searchParams }: Params) {
  const { org } = await params;
  const { before, beforeId } = (await searchParams) ?? {};
  // The page older than the one before it: the cursor is the time and id
  // of the oldest mail that page held.
  const older = before && beforeId ? { before, beforeId } : undefined;
  const locale = await readLocale();
  const t = translator(locale);
  const read = await lookupMyOrgMail(older);

  if (read.status !== "ok") {
    return (
      <ListPage title={t("orgMail.title")}>
        <Banner
          tone={read.status === "unreachable" ? "warn" : "info"}
          title={t(
            read.status === "unreachable"
              ? "orgMail.unreachable"
              : "orgMail.readRefused",
          )}
        />
      </ListPage>
    );
  }

  const mail = read.data.filter((one) => slugFromGrn(one.org) === org);
  // A full read may have more behind it, in this organization or another.
  const oldest = read.data[read.data.length - 1];
  const base = `/console/orgs/${encodeURIComponent(org)}/mail`;
  const olderHref =
    read.data.length >= OrgMailLimit && oldest
      ? `${base}?${new URLSearchParams({ before: oldest.sentAt, beforeId: oldest.id })}`
      : undefined;
  return (
    <ListPage
      title={t("orgMail.title")}
      description={t("orgMail.description")}
      count={mail.length}
    >
      {mail.length === 0 ? (
        <p role="note" className="text-muted-foreground">
          {t("orgMail.none")}
        </p>
      ) : (
        <ul aria-label={t("orgMail.title")} className="flex flex-col gap-4">
          {mail.map((one) => (
            <li key={one.id}>
              <article className="flex flex-col gap-2 rounded-xl border p-4">
                <header className="flex flex-col gap-1">
                  <h2 className="text-lg font-semibold break-words">
                    {one.subject}
                  </h2>
                  <p className="text-sm text-muted-foreground">
                    {t("orgMail.from", { sender: one.senderName })} ·{" "}
                    <LocalTime value={one.sentAt} locale={locale} />
                  </p>
                </header>
                <p className="whitespace-pre-wrap break-words">{one.body}</p>
              </article>
            </li>
          ))}
        </ul>
      )}
      {(older || olderHref) && (
        <nav aria-label={t("orgMail.pages")} className="flex gap-4">
          {older && (
            <Link className="underline" href={base}>
              {t("orgMail.newest")}
            </Link>
          )}
          {olderHref && (
            <Link className="underline" href={olderHref}>
              {t("orgMail.older")}
            </Link>
          )}
        </nav>
      )}
    </ListPage>
  );
}
