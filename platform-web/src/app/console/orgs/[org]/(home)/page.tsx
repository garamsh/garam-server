import type { Metadata } from "next";
import { redirect } from "next/navigation";
import { Suspense } from "react";

import { getOrg } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { coworkHref } from "../../../_components/cowork/links";
import { orgHref } from "../../../_components/navigation";
import { PageHeader } from "../../../_components/page-header";
import { holdsNothing, readHome } from "./_components/read-home";
import { Counts, Section } from "./_components/sections";

type Params = { params: Promise<{ org: string }> };

/** Titles the route with the org's name; its identifier is not a title. */
export async function generateMetadata({ params }: Params): Promise<Metadata> {
  const org = await getOrg((await params).org);
  return { title: org.status === "ok" ? `${org.data.name} — garam` : "garam" };
}

/**
 * Home: under the organization's name, what waits for the caller, what
 * its bots did and the documents that changed last, each opening the
 * thing. The three groups are read side by side and each is drawn when
 * its own reads answer. A group with nothing in it is left out, and
 * with nothing in any the organization opens on Chat. That is settled
 * before anything is drawn: a redirect thrown from a part that streams
 * after the page has begun reaches the browser as a second load of the
 * whole document, under whoever had started to use the first. So no
 * loading boundary stands over this route either. The organization is
 * read for itself, so one the caller cannot read answers 404
 * (ADR-0011).
 */
export default async function HomePage({ params }: Params) {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const { org: slug } = await params;
  // Started beside the organization's own read rather than after it,
  // so Home's reads cost no round trip of their own.
  const reads = readHome(slug, locale, timeZone);
  const org = await getOrg(slug);

  if (org.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={slug} description={t("nav.home")} />
        <ApiUnreachable subject={t("home.subject")} />
      </div>
    );
  }

  if (org.status === "ok" && (await holdsNothing(reads))) {
    redirect(orgHref(slug, "chat"));
  }

  return (
    <div className="mx-auto w-full max-w-220">
      {/* A phone names the organization in the bar above. */}
      <div className="max-sm:sr-only sm:mb-6.5 sm:flex sm:min-h-11 sm:items-center">
        <div className="flex flex-wrap items-baseline gap-x-3">
          <h1 className="screen-title leading-[1.35]">{org.data.name}</h1>
          <Suspense>
            <Counts reads={reads} t={t} />
          </Suspense>
        </div>
      </div>
      <div className="grid grid-cols-1 gap-x-6 gap-y-6.5 sm:grid-cols-2 sm:gap-y-8.5">
        <Suspense>
          <Section
            group={reads.turn}
            title={t("home.turn")}
            link={{
              href: `/console/inbox?in=${encodeURIComponent(slug)}`,
              label: t("home.turn.link"),
            }}
            unread={t("home.turn.subject")}
            counted
          />
        </Suspense>
        <Suspense>
          <Section
            group={reads.said}
            title={t("home.said")}
            link={{ href: orgHref(slug, "chat"), label: t("home.said.link") }}
            unread={t("home.said.subject")}
            half
          />
        </Suspense>
        <Suspense>
          <Section
            group={reads.documents}
            title={t("home.documents")}
            link={{ href: coworkHref(slug), label: t("home.documents.link") }}
            unread={t("home.documents.subject")}
            half
          />
        </Suspense>
      </div>
    </div>
  );
}
