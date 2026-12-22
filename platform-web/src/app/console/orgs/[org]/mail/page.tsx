import type { Metadata } from "next";

import { LocalTime } from "@/components/local-time";
import Link from "next/link";

import { getSession } from "@/features/auth";
import { lookupMyOrgMail, slugFromGrn } from "@/features/orgs";
import { tasksServed } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { Banner } from "@garam/design/components/banner";

import { Inbox } from "../../../_components/tasks/inbox";
import { ListPage } from "../../../_components/templates/list-page";

/** Head metadata for the mail route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgMail.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams?: Promise<{ page?: string; tab?: string }>;
};

/**
 * The mail an administrator sent to every member of the organization
 * (ADR-0282), newest first. Any member reads their own; it asks for no
 * permission and takes no reply. A list garam did not answer is said,
 * never shown as empty.
 */
export default async function OrgMailPage({ params, searchParams }: Params) {
  const { org } = await params;
  // The page older than the one before it, by the token that page
  // answered.
  const { page: older, tab } = (await searchParams) ?? {};
  const locale = await readLocale();
  const t = translator(locale);
  const [read, served, session] = await Promise.all([
    lookupMyOrgMail(older),
    tasksServed(),
    getSession(),
  ]);
  // Where the server holds tasks this is the person's Inbox, the
  // organization's mail under its notices; elsewhere it is the mail.
  const inbox = served && session.status === "signed-in";
  const framed = (body: React.ReactNode, count?: number) =>
    inbox ? (
      <ListPage title={t("tasks.title")}>
        <Inbox
          person={session.user.grn}
          initialTab={older || tab === "notices" ? "notices" : "tasks"}
        >
          <section
            aria-label={t("orgMail.title")}
            className="flex flex-col gap-4"
          >
            <h2 className="text-sm font-semibold text-muted-foreground">
              {t("orgMail.title")}
            </h2>
            {body}
          </section>
        </Inbox>
      </ListPage>
    ) : (
      <ListPage title={t("orgMail.title")} count={count}>
        {body}
      </ListPage>
    );

  if (read.status !== "ok") {
    return framed(
      <Banner
        tone={read.status === "unreachable" ? "warn" : "info"}
        title={t(
          read.status === "unreachable"
            ? "orgMail.unreachable"
            : "orgMail.readRefused",
        )}
      />,
    );
  }

  const mail = read.data.mail.filter((one) => slugFromGrn(one.org) === org);
  // A page may have more behind it, in this organization or another.
  const base = `/console/orgs/${encodeURIComponent(org)}/mail`;
  const olderHref = read.data.nextPageToken
    ? `${base}?${new URLSearchParams({ page: read.data.nextPageToken })}`
    : undefined;
  return framed(
    <>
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
            <Link
              className="underline"
              href={inbox ? `${base}?tab=notices` : base}
            >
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
    </>,
    mail.length,
  );
}
