import type { Metadata } from "next";

import { LocalTime } from "@/components/local-time";
import { Markdown } from "@garam/design/components/markdown";
import Link from "next/link";
import { Fragment, Suspense } from "react";

import { getSession } from "@/features/auth";
import { lookupMyOrgMail } from "@/features/orgs";
import { tasksServed } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import type { Locale } from "@/lib/locale";
import { translator } from "@/lib/messages";
import { Banner } from "@garam/design/components/banner";

import { listConsoleOrgs } from "../../../_components/console-orgs";
import { answered } from "../../../_components/answered";
import { KeptScreen } from "../../../_components/last-read";
import { inboxAbout, mailAbout } from "../../../_components/last-read-about";
import { Refused } from "../../../_components/loss";
import { orgHref } from "../../../_components/navigation";
import { Inbox } from "../../../_components/tasks/inbox";
import { InOrgs, MailFrom } from "../../../_components/tasks/inbox-context";
import { MailRows } from "../../../_components/tasks/mail-rows";
import { RowsLoading } from "../../../_components/tasks/rows-loading";
import { UnreadLine } from "../../../_components/unread-line";
import { ListPage } from "../../../_components/templates/list-page";
import { siteUrl } from "@/lib/site-url";
import { MailHeader } from "./_components/mail-header";
import { Remembered } from "../../../_components/remembered";
import { stamp } from "../../../_components/stamp";

/** Head metadata for the mail route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("orgMail.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams?: Promise<{
    page?: string;
    tab?: string;
    /** Organizations asked for again, each read alone. */
    retry?: string | string[];
    /** The one organization whose older mail this page is of. */
    only?: string;
    /** Counts the askings, so that asking again is another address. */
    try?: string;
  }>;
};

/** How long the browser may draw the screen again from memory. */
export const unstable_dynamicStaleTime = 1800;

/**
 * The mail administrators sent to every member of each organization of
 * the reader (ADR-0282), newest first. Any member reads their own; it asks for no
 * permission and takes no reply. A list garam did not answer is said,
 * never shown as empty.
 */
export default async function OrgMailPage({ params, searchParams }: Params) {
  const { org } = await params;
  const query = await searchParams;
  async function again() {
    "use server";
    return answered(view(org, query));
  }
  return (
    <Remembered stamp={stamp()} again={again}>
      {await answered(view(org, query))}
    </Remembered>
  );
}

async function view(org: string, query: Awaited<Params["searchParams"]>) {
  // The page older than the one before it, by the token that page
  // answered.
  const { page: older, retry, only, try: tried } = query ?? {};
  const asked = [retry ?? []].flat();
  const locale = await readLocale();
  const t = translator(locale);
  const [served, session, orgs] = await Promise.all([
    tasksServed(),
    getSession(),
    listConsoleOrgs(),
  ]);
  // Where the server holds tasks this is the person's Inbox, the
  // organization's mail under its notices; elsewhere it is the mail.
  const inbox = served && session.status === "signed-in";
  const body = mail({ org, older, only, asked, tried, locale, inbox });
  if (inbox) {
    // The mail is not waited for: the Inbox shows its own lists first.
    return (
      <KeptScreen whole about={inboxAbout(org, older, only)}>
        <Inbox
          org={org}
          download={siteUrl("/download")}
          // What one person was read is dropped with them.
          key={session.user.grn}
          person={session.user.grn}
          initialTab={older ? "notices" : "tasks"}
          sole={orgs.status === "ok" && orgs.orgs.length === 1}
        >
          <Suspense fallback={<RowsLoading />}>
            {body.then((read) =>
              // Where no mail came there is nothing to head.
              read.bare ? (
                read.body
              ) : (
                <>
                  {/* Said only of organizations: with none named and
                    something not read, there may yet be mail. */}
                  {read.orgs?.length ? <MailFrom orgs={read.orgs} /> : null}
                  {/* What names no organization stays however narrowed. */}
                  <InOrgs
                    orgs={
                      read.outside ? undefined : read.orgs?.map((one) => one.id)
                    }
                  >
                    <section aria-label={t("orgMail.section")}>
                      {read.body}
                    </section>
                  </InOrgs>
                </>
              ),
            )}
          </Suspense>
        </Inbox>
      </KeptScreen>
    );
  }
  const read = await body;
  return (
    <ListPage title={t("orgMail.title")} count={read.count}>
      {read.body}
    </ListPage>
  );
}

/** The mail as this page lists it, and how many letters there are. */
async function mail({
  org,
  older,
  only,
  asked,
  tried,
  locale,
  inbox,
}: {
  org: string;
  older?: string;
  only?: string;
  asked: string[];
  tried?: string;
  locale: Locale;
  inbox: boolean;
}): Promise<{
  body: React.ReactNode;
  count?: number;
  bare?: boolean;
  /** Whom the mail, or what is said to be missing of it, is from. */
  orgs?: { id: string; name: string }[];
  /** Whether some of it, of no organization named, was not read. */
  outside?: boolean;
}> {
  const t = translator(locale);
  const read = await lookupMyOrgMail(older, only);
  const about = mailAbout(org, older, only);
  if (read.status !== "ok") {
    const unreachable = read.status === "unreachable";
    const said = (
      <Banner
        tone={unreachable ? "warn" : "info"}
        title={t(unreachable ? "orgMail.unreachable" : "orgMail.readRefused")}
      />
    );
    return {
      body: (
        <>
          {!unreachable && <Refused />}
          <KeptScreen about={about} failed failure={unreachable && said}>
            {said}
          </KeptScreen>
        </>
      ),
    };
  }

  // An organization asked for again is read alone, with the token this
  // page was asked with.
  const lacking = (read.data.orgs ?? []).filter((one) => one.state !== "read");
  const alone = await Promise.all(
    lacking
      .filter((one) => asked.includes(one.org))
      .map(async (one) => ({
        org: one.org,
        name: one.name,
        read: await lookupMyOrgMail(older, one.org),
      })),
  );
  const found = alone.flatMap((one) =>
    one.read.status === "ok" &&
    one.read.data.orgs?.every((o) => o.state === "read") !== false
      ? [
          {
            org: one.org,
            name: one.name,
            mail: one.read.data.mail,
            next: one.read.data.nextPageToken,
          },
        ]
      : [],
  );
  const missed = lacking.filter(
    (one) => !found.some((part) => part.org === one.org),
  );
  const listed =
    found.length === 0
      ? read.data.mail
      : [
          ...new Map(
            [...read.data.mail, ...found.flatMap((part) => part.mail)].map(
              (one) => [one.id, one],
            ),
          ).values(),
        ].sort((a, b) => Date.parse(b.sentAt) - Date.parse(a.sentAt));
  const outside =
    read.data.outsideOrgs !== undefined && read.data.outsideOrgs !== "read";
  // This page again, reading those organizations alone.
  const again = (...orgs: string[]) => {
    const query = new URLSearchParams();
    if (older) query.set("page", older);
    if (inbox) query.set("tab", "notices");
    if (only) query.set("only", only);
    for (const one of new Set([...asked, ...orgs])) query.append("retry", one);
    query.set("try", String((Number(tried) || 0) + 1));
    return orgHref(org, query.size ? `mail?${query}` : "mail");
  };
  const pageHref = (page: string, of?: string) =>
    orgHref(
      org,
      `mail?${new URLSearchParams({ page, ...(of ? { only: of } : {}) })}`,
    );
  const olderHref = read.data.nextPageToken
    ? pageHref(read.data.nextPageToken, only)
    : undefined;
  const none = listed.length === 0 && missed.length === 0 && !outside;
  if (inbox && none && !older)
    return { body: <MailFrom orgs={[]} />, bare: true };
  const body = (
    <>
      {missed.map((one) => {
        const line = (
          <UnreadLine
            words={t("orgMail.orgUnread", { name: one.name })}
            retry={t("orgMail.retry")}
            retryName={t("orgMail.retryOrg", { name: one.name })}
            again={again(one.org)}
          />
        );
        return inbox ? (
          <InOrgs key={one.org} orgs={[one.org]}>
            {line}
          </InOrgs>
        ) : (
          <Fragment key={one.org}>{line}</Fragment>
        );
      })}
      {outside && (
        <UnreadLine
          words={t("orgMail.outsideUnread")}
          retry={t("orgMail.retry")}
          again={again()}
        />
      )}
      {none ? (
        <p role="note" className="px-3 py-2 text-muted-foreground">
          {t("orgMail.none")}
        </p>
      ) : listed.length === 0 ? null : inbox ? (
        <MailRows mail={listed} />
      ) : (
        <ul aria-label={t("orgMail.title")} className="flex flex-col gap-4">
          {listed.map((one) => (
            <li key={one.id}>
              <article className="flex flex-col gap-2 rounded-xl border p-4">
                <MailHeader
                  mail={one}
                  time={<LocalTime value={one.sentAt} locale={locale} />}
                />
                <Markdown copyLabel={t("shared.copyCode")} text={one.body} />
              </article>
            </li>
          ))}
        </ul>
      )}
      {(older || olderHref || found.some((part) => part.next)) && (
        <nav
          aria-label={t("orgMail.pages")}
          className={inbox ? "flex gap-4 px-3 py-2" : "flex gap-4"}
        >
          {older && (
            <Link
              className="underline"
              href={orgHref(org, inbox ? "mail?tab=notices" : "mail")}
            >
              {t("orgMail.newest")}
            </Link>
          )}
          {olderHref && (
            <Link className="underline" href={olderHref}>
              {t("orgMail.older")}
            </Link>
          )}
          {/* What was read alone goes on by its own token. */}
          {found.map(
            (part) =>
              part.next && (
                <Link
                  key={part.org}
                  className="underline"
                  href={pageHref(part.next, part.org)}
                >
                  {t("orgMail.olderOf", { name: part.name })}
                </Link>
              ),
          )}
        </nav>
      )}
    </>
  );
  const orgs = new Map([
    ...missed.map((one) => [one.org, one.name] as const),
    ...listed.map((one) => [one.org, one.orgName] as const),
  ]);
  return {
    body: <KeptScreen about={about}>{body}</KeptScreen>,
    outside,
    count: listed.length,
    orgs: [...orgs].map(([id, name]) => ({ id, name })),
  };
}
