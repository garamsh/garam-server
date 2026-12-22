import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { LocalTime } from "@/components/local-time";
import { getSession } from "@/features/auth";
import { lookupSharedPage, servesSharedComments } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../_components/api-unreachable";
import { EditShared } from "../../_components/cowork/edit-shared";
import { ExportMenu } from "../../_components/cowork/export-menu";
import { SharedView } from "../../_components/cowork/shared-view";
import { PageHeader } from "../../_components/page-header";

/** Head metadata for a shared page, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.sharedWithMe") };
}

type Params = {
  params: Promise<{ share: string }>;
  searchParams: Promise<{ comment?: string | string[] }>;
};

/**
 * A page shared with the signed-in person (ADR-0299). A personal page's
 * copy is the content its owner's PC last sent, so it reads the same
 * whether that PC is on or off. The person comments, exports it, and
 * edits it where its owner allowed. `?comment=` opens it at a
 * conversation.
 */
export default async function SharedPage({ params, searchParams }: Params) {
  const { share } = await params;
  const { comment } = await searchParams;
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
  const [comments, session] = await Promise.all([
    servesSharedComments(share),
    getSession(),
  ]);
  const viewer =
    session.status === "signed-in"
      ? { id: session.user.grn, name: session.user.nickname }
      : { id: "", name: "" };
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
        {page.role === "edit" && (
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
      <SharedView
        key={page.share}
        page={page}
        viewer={viewer}
        commentsServed={comments}
        comment={typeof comment === "string" ? comment : undefined}
      />
    </div>
  );
}
