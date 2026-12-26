import type { Metadata } from "next";

import {
  getOrg,
  lookupCoworkFilePages,
  lookupCoworkPeople,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { OrgCoworkFiles } from "../../../../_components/cowork/cowork-files";
import { RefusedRead } from "../../../../_components/refused-read";
import { ScreenPage } from "../../../../_components/screen-page";

/** Head metadata for the files, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.files") };
}

/**
 * Every file of the organization's Cowork, wherever it lies (ADR-0423).
 * A read the server refused or never answered is said, never shown as an
 * empty list.
 */
export default async function CoworkFiles({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);
  const [found, files, people] = await Promise.all([
    getOrg(org),
    lookupCoworkFilePages(org),
    lookupCoworkPeople(org),
  ]);
  const said = (body: React.ReactNode) => (
    <ScreenPage title={t("cowork.files")}>{body}</ScreenPage>
  );
  if ([found, files].some((read) => read.status === "unreachable")) {
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (files.status !== "ok") {
    return said(<RefusedRead subject={t("cowork.subject")} />);
  }
  return (
    <div data-fill className="flex min-h-0 flex-1 flex-col">
      <OrgCoworkFiles
        org={org}
        first={files.data.pages}
        next={files.data.nextPageToken}
        names={Object.fromEntries(people.map((one) => [one.id, one.name]))}
        now={new Date().toISOString()}
        timeZone={timeZone}
      />
    </div>
  );
}
