import { LayoutGrid } from "lucide-react";
import type { Metadata } from "next";

import { getOrg, lookupCoworkChildren } from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { coworkHref } from "../../../_components/cowork/types";
import { EmptyState } from "../../../_components/empty-state";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";
import { Children, Pages, ViewToggle, viewOf } from "./_components/children";
import { NewNode } from "./_components/new-node";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ view?: string; after?: string }>;
};

/**
 * The organization's Cowork home (mockup 14 screen 06): its root
 * drawer, named for the organization, with what it holds as cards or a
 * table. The trash and the bots' memory are the column's, not cards. A
 * read the server refused or never answered is said, never shown as an
 * empty drawer.
 */
export default async function CoworkHome({ params, searchParams }: Params) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const locale = await readLocale();
  const t = translator(locale);

  const [found, children, permissions] = await Promise.all([
    getOrg(org),
    lookupCoworkChildren(org, "", query.after),
    checkPermissions(org, { write: { action: "iam:document.write" } }),
  ]);
  if (found.status === "unreachable" || children.status === "unreachable") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("cowork.title")} />
        <ApiUnreachable subject={t("cowork.subject")} />
      </div>
    );
  }
  if (children.status === "forbidden") {
    return (
      <div className="flex flex-col gap-6">
        <PageHeader title={t("cowork.title")} />
        <RefusedRead subject={t("cowork.subject")} />
      </div>
    );
  }

  const name = found.data.name;
  const mayWrite = permissions.get("write") !== "denied";
  const nodes = children.data.nodes.filter((node) => !node.reserved);
  const view = viewOf(query.view);
  const whole = !children.data.next && !query.after;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={name}
        description={
          whole ? t("cowork.items", { count: nodes.length }) : undefined
        }
      >
        <ViewToggle href={coworkHref(org)} view={view} t={t} />
        {mayWrite && nodes.length > 0 && (
          <NewNode org={org} parent="" parentName={name} />
        )}
      </PageHeader>

      {nodes.length === 0 ? (
        <EmptyState
          icon={LayoutGrid}
          title={t("cowork.empty")}
          action={
            mayWrite && <NewNode org={org} parent="" parentName={name} first />
          }
        />
      ) : (
        <Children org={org} nodes={nodes} view={view} t={t} locale={locale} />
      )}
      <Pages
        href={coworkHref(org)}
        view={view}
        next={children.data.next}
        after={query.after}
        t={t}
      />
    </div>
  );
}
