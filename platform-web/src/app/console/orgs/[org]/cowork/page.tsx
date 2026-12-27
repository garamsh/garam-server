import type { Metadata } from "next";

import {
  getOrg,
  lookupCoworkPeople,
  lookupCoworkRecentPages,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import { answered } from "../../../_components/answered";
import { Refused } from "../../../_components/loss";
import { ApiUnreachable } from "../../../_components/api-unreachable";
import { OrgCoworkHome } from "../../../_components/cowork/cowork-home";
import { RefusedRead } from "../../../_components/refused-read";
import { ScreenPage } from "../../../_components/screen-page";
import { Remembered } from "../../../_components/remembered";
import { stamp } from "../../../_components/stamp";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

/** How long the browser may draw the screen again from memory. */
export const unstable_dynamicStaleTime = 1800;

/**
 * The organization's Cowork home: the pages that changed last. A read
 * the server refused or never answered is said, never shown as an empty
 * list.
 */
export default async function CoworkHome({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  async function again() {
    "use server";
    return answered(view(org));
  }
  return (
    <Remembered stamp={stamp()} again={again}>
      {await answered(view(org))}
    </Remembered>
  );
}

async function view(org: string) {
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const [found, recent, people] = await Promise.all([
    getOrg(org),
    lookupCoworkRecentPages(org),
    lookupCoworkPeople(org),
  ]);
  const said = (body: React.ReactNode) => (
    <ScreenPage title={t("cowork.recent")}>{body}</ScreenPage>
  );
  if ([found, recent].some((read) => read.status === "unreachable")) {
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (recent.status !== "ok") {
    return said(
      <>
        <Refused />
        <RefusedRead subject={t("cowork.subject")} />
      </>,
    );
  }
  return (
    <div data-fill className="flex min-h-0 flex-1 flex-col">
      <OrgCoworkHome
        org={org}
        pages={recent.data.pages}
        partial={recent.data.partial ?? false}
        names={Object.fromEntries(people.map((one) => [one.id, one.name]))}
        now={new Date().toISOString()}
        timeZone={timeZone}
      />
    </div>
  );
}
