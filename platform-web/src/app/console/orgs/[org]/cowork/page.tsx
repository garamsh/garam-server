import { LayoutGrid } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { getOrg, lookupCoworkRootPages } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { coworkHref, TYPE_ICON } from "../../../_components/cowork/links";
import { NewPageButton } from "../../../_components/cowork/new-page-button";
import { EmptyState } from "../../../_components/empty-state";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

/**
 * The organization's Cowork home: the pages at the top, named for the
 * organization. The bots' memory is the column's. A read the server
 * refused or never answered is said, never shown as an empty list.
 */
export default async function CoworkHome({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const t = translator(await readLocale());
  const [found, roots, permissions, timeZone] = await Promise.all([
    getOrg(org),
    lookupCoworkRootPages(org),
    checkPermissions(org, { write: { action: "iam:document.write" } }),
    readTimeZone(),
  ]);
  const said = (body: React.ReactNode) => (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("cowork.title")} />
      {body}
    </div>
  );
  if (found.status === "unreachable" || roots.status === "unreachable") {
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (roots.status === "forbidden") {
    return said(<RefusedRead subject={t("cowork.subject")} />);
  }

  const mayWrite = permissions.get("write") !== "denied";
  const pages = roots.data.pages
    .filter((page) => !page.reserved)
    .sort((a, b) => (a.position < b.position ? -1 : 1));
  const newPage = mayWrite && (
    <NewPageButton org={org} after={pages.at(-1)?.id} timeZone={timeZone} />
  );

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={found.data.name}
        count={pages.length > 0 ? pages.length : undefined}
      >
        {pages.length > 0 && newPage}
      </PageHeader>
      {pages.length === 0 ? (
        <EmptyState
          icon={LayoutGrid}
          title={t("cowork.empty")}
          action={newPage}
        />
      ) : (
        <ul className="flex flex-col divide-y">
          {pages.map((page) => {
            const Icon = TYPE_ICON[page.kind];
            return (
              <li key={page.id}>
                <Link
                  href={coworkHref(org, page.id)}
                  className="flex items-center gap-3 py-2 text-sm underline-offset-4 hover:underline"
                >
                  <Icon aria-hidden className="size-4 text-muted-foreground" />
                  {page.title || t("cowork.w.untitled")}
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
