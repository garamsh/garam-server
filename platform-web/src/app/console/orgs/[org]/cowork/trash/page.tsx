import { Trash2 } from "lucide-react";
import type { Metadata } from "next";

import {
  lookupCoworkPage,
  lookupCoworkPageTree,
  lookupCoworkTrash,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { TrashList } from "../../../../_components/cowork/trash-list";
import { EmptyState } from "../../../../_components/empty-state";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";

/** Head metadata for the trash, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.w.trash") };
}

/**
 * The organization's trash: each page with where it was trashed from,
 * to restore or, for its author or a document manager, to delete for
 * good. The platform refuses anyone else.
 */
export default async function CoworkTrash({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [trash, tree, permissions] = await Promise.all([
    lookupCoworkTrash(org),
    lookupCoworkPageTree(org),
    checkPermissions(org, { write: { action: "iam:document.write" } }),
  ]);
  const header = <PageHeader title={t("cowork.w.trash")} />;
  if (trash.status !== "ok") {
    return (
      <div className="flex flex-col gap-6">
        {header}
        {trash.status === "unreachable" ? (
          <ApiUnreachable subject={t("cowork.subject")} />
        ) : (
          <RefusedRead subject={t("cowork.subject")} />
        )}
      </div>
    );
  }
  const pages = trash.data.pages;

  const titles = new Map(
    tree.status === "ok"
      ? tree.data.pages.map((page) => [page.id, page.title])
      : [],
  );
  // The tree leaves out the bots' memory, so a page trashed from there
  // has its parent read on its own.
  const missing = [
    ...new Set(
      pages.flatMap((p) =>
        p.parent !== undefined && !titles.has(p.parent) ? [p.parent] : [],
      ),
    ),
  ];
  await Promise.all(
    missing.map(async (id) => {
      const found = await lookupCoworkPage(org, id);
      if (found.status === "ok") titles.set(id, found.data.title);
    }),
  );

  return (
    <div className="flex flex-col gap-6">
      {header}
      {pages.length === 0 ? (
        <EmptyState icon={Trash2} title={t("cowork.w.trashEmpty")} />
      ) : (
        <TrashList
          org={org}
          locale={locale}
          mayWrite={permissions.get("write") !== "denied"}
          rows={pages.map((page) => ({
            id: page.id,
            kind: page.kind,
            title: page.title || t("cowork.w.untitled"),
            from:
              page.parent === undefined
                ? t("cowork.top")
                : titles.get(page.parent) || t("cowork.w.untitled"),
            changedAt: page.changedAt,
          }))}
        />
      )}
    </div>
  );
}
