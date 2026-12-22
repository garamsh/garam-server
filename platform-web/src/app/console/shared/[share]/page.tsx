import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { LocalTime } from "@/components/local-time";
import { lookupSharedPage } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../_components/api-unreachable";
import { Comments, EditShared } from "../../_components/cowork/comments";
import { ExportMenu } from "../../_components/cowork/export-menu";
import { PageHeader } from "../../_components/page-header";

/** Head metadata for a shared page, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.sharedWithMe") };
}

type Params = { params: Promise<{ share: string }> };

/**
 * A page shared with the signed-in person (ADR-0299). A personal page's
 * copy is the content its owner's PC last sent, so it reads the same
 * whether that PC is on or off. The person comments, exports it, and
 * edits it where its owner allowed.
 */
export default async function SharedPage({ params }: Params) {
  const { share } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const read = await lookupSharedPage(share);
  if (read.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("cowork.sharedWithMe")} />
        <ApiUnreachable subject={t("cowork.sharedWithMe.subject")} />
      </div>
    );
  }
  if (read.status !== "ok") notFound();
  const page = read.data;
  const href = `/console/shared/${encodeURIComponent(page.share)}`;
  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={page.name}
        description={
          page.kind === "node"
            ? t("cowork.shared.fromOrg", { org: page.orgName ?? "" })
            : t("cowork.shared.fromPerson", {
                name: page.ownerName || page.owner,
              })
        }
      >
        <ExportMenu href={`${href}/export`} />
        {(page.role === "edit" || page.role === "manage") && (
          <EditShared
            share={page.share}
            name={page.name}
            version={page.version}
            body={page.body ?? ""}
          />
        )}
      </PageHeader>
      <p className="text-sm text-muted-foreground">
        {t(`cowork.share.${page.role}`)} ·{" "}
        {t("cowork.version", { version: page.version })} ·{" "}
        <LocalTime value={page.changedAt} locale={locale} />
      </p>
      <section aria-label={t("cowork.body")} className="flex flex-col gap-3">
        {page.body ? (
          <pre className="overflow-x-auto rounded-lg border p-4 text-sm whitespace-pre-wrap">
            {page.body}
          </pre>
        ) : (
          <p className="text-sm text-muted-foreground">{t("cowork.noBody")}</p>
        )}
      </section>
      <Comments comments={page.comments} target={{ share: page.share }} />
    </div>
  );
}
