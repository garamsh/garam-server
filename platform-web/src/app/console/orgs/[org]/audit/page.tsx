import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import { getOrg, listAuditRecords } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { orgHref } from "../../../_components/navigation";
import { RefusedRead } from "../../../_components/refused-read";
import { ListPage } from "../../../_components/templates/list-page";
import { AuditTable } from "./_components/audit-table";

/** Head metadata for the audit route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("audit.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ page?: string }>;
};

/**
 * The organization's audit records, newest first, a page at a time
 * (ADR-0176). The policy service decides the read on `iam:audit.read`,
 * so a refusal is said and never shown as an empty list. The
 * organization is read for itself, so one the caller cannot read
 * answers 404 (ADR-0011). The page token of the next page is the
 * `page` search parameter.
 */
export default async function AuditPage({ params, searchParams }: Params) {
  const t = translator(await readLocale());
  const [{ org }, { page }] = await Promise.all([params, searchParams]);
  const [organization, records] = await Promise.all([
    getOrg(org),
    listAuditRecords(org, page),
  ]);

  return (
    <ListPage title={t("nav.audit")} description={t("audit.description")}>
      {organization.status === "unreachable" ||
      records.status === "unreachable" ? (
        <ApiUnreachable subject={t("audit.subject")} />
      ) : records.status === "forbidden" ? (
        <RefusedRead subject={t("audit.subject")} />
      ) : (
        <>
          <AuditTable records={records.data.records} />
          {records.data.nextPageToken && (
            <div>
              <Button asChild variant="outline">
                <Link
                  href={`${orgHref(org, "audit")}?page=${encodeURIComponent(records.data.nextPageToken)}`}
                >
                  {t("audit.older")}
                </Link>
              </Button>
            </div>
          )}
        </>
      )}
    </ListPage>
  );
}
