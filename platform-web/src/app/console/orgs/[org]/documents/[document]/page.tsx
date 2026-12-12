import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";

import { LocalTime } from "@/components/local-time";
import { lookupDocument } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { orgHref } from "../../../../_components/navigation";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { CanvasView } from "../_components/canvas-view";
import { EditDocument } from "../_components/edit-document";
import { lookupNames } from "../_components/names";
import { ShareDocument } from "../_components/share-document";

/** Head metadata for the documents route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("documents.pageTitle") };
}

type Params = { params: Promise<{ org: string; document: string }> };

/**
 * One document (ADR-0277): its text as written, what the organization's
 * members may do to it, and where the caller may change it or share it.
 * HTML is shown as text, never run, and a canvas is drawn page by page.
 */
export default async function DocumentPage({ params }: Params) {
  const { org, document } = await params;
  const locale = await readLocale();
  const t = translator(locale);

  const [found, nameOf] = await Promise.all([
    lookupDocument(org, document),
    lookupNames(org),
  ]);
  if (found.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("documents.title")} />
        <ApiUnreachable subject={t("documents.subject")} />
      </div>
    );
  }
  if (found.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("documents.title")} />
        <RefusedRead subject={t("documents.subject")} />
      </div>
    );
  }
  if (found.status !== "ok") notFound();
  const doc = found.data;

  return (
    <div className="flex flex-col gap-6">
      <Link
        href={orgHref(org, "documents")}
        className="text-sm text-muted-foreground underline-offset-4 hover:underline"
      >
        {t("documents.back")}
      </Link>
      <PageHeader title={doc.title} description={doc.description || undefined}>
        {doc.canShare && (
          <ShareDocument
            org={org}
            id={doc.id}
            organization={org}
            access={doc.access}
            locale={locale}
          />
        )}
        {doc.canEdit && doc.format !== "canvas" && (
          <EditDocument
            org={org}
            id={doc.id}
            version={doc.version}
            title={doc.title}
            description={doc.description}
            content={doc.content}
            locale={locale}
          />
        )}
      </PageHeader>

      <p className="text-sm text-muted-foreground">
        {t("documents.sharedBy", {
          name: nameOf(doc.author),
          editor: nameOf(doc.editor),
        })}{" "}
        · {t("documents.version", { version: doc.version })} ·{" "}
        <LocalTime value={doc.changedAt} locale={locale} />
      </p>
      {!doc.canEdit && (
        <p className="text-sm text-muted-foreground">
          {t("documents.viewOnly")}
        </p>
      )}

      <section
        aria-label={t("documents.content")}
        className="flex flex-col gap-3"
      >
        {doc.format === "canvas" ? (
          <CanvasView content={doc.content} t={t} />
        ) : (
          <>
            {doc.format === "html" && (
              <p className="text-sm text-muted-foreground">
                {t("documents.htmlSource")}
              </p>
            )}
            <pre className="overflow-x-auto rounded-lg border p-4 text-sm whitespace-pre-wrap">
              {doc.content}
            </pre>
          </>
        )}
      </section>

      <section className="flex flex-col gap-1 text-sm">
        <h2 className="font-medium">{t("documents.shareTitle")}</h2>
        <p>
          {t("documents.members", { organization: org })}:{" "}
          {t(`documents.access.${doc.access}`)}
        </p>
        <p>
          {t("documents.outside", { organization: org })}:{" "}
          {t("documents.noAccess")}
        </p>
      </section>
    </div>
  );
}
