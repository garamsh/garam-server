import { Trash2 } from "lucide-react";
import type { Metadata } from "next";

import { getSession } from "@/features/auth";
import {
  lookupCoworkPage,
  lookupCoworkPageTree,
  lookupCoworkTrash,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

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
 * to restore where the caller may edit the page, and to delete for good
 * where they may also manage it or made it, as the platform decides.
 */
export default async function CoworkTrash({
  params,
}: {
  params: Promise<{ org: string }>;
}) {
  const { org } = await params;
  const locale = await readLocale();
  const t = translator(locale);
  const [trash, tree, session] = await Promise.all([
    lookupCoworkTrash(org),
    lookupCoworkPageTree(org),
    getSession(),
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
  const me = session.status === "signed-in" ? session.user.grn : "";

  const titles = new Map<string, string>();
  // Without the tree the places are left unsaid, rather than every
  // parent read one by one.
  if (tree.status === "ok") {
    for (const page of tree.data.pages) titles.set(page.id, page.title);
    // The tree leaves out the bots' memory, so a page trashed from
    // there has its parent read on its own.
    const missing = new Set(
      pages.flatMap((p) =>
        p.parent !== undefined && !titles.has(p.parent) ? [p.parent] : [],
      ),
    );
    await Promise.all(
      [...missing].map(async (id) => {
        const found = await lookupCoworkPage(org, id);
        if (found.status === "ok") titles.set(id, found.data.title);
      }),
    );
  }
  const untitled = t("cowork.w.untitled");
  // A parent that could not be read is left blank, which a parent
  // with no title is not.
  const from = (parent: string | undefined) => {
    if (parent === undefined) return t("cowork.top");
    const title = titles.get(parent);
    return title === undefined ? "" : title || untitled;
  };

  return (
    <div className="flex flex-col gap-6">
      {header}
      {pages.length === 0 ? (
        <EmptyState icon={Trash2} title={t("cowork.w.trashEmpty")} />
      ) : (
        <TrashList
          org={org}
          locale={locale}
          rows={pages.map((page) => {
            const { role } = page.access;
            const edits = role === "edit" || role === "manage";
            return {
              id: page.id,
              kind: page.kind,
              title: page.title || untitled,
              from: from(page.parent),
              changedAt: page.changedAt,
              canRestore: edits,
              canPurge: edits && (role === "manage" || page.author === me),
            };
          })}
        />
      )}
    </div>
  );
}
