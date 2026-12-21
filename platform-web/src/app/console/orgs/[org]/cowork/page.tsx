import { LayoutGrid } from "lucide-react";
import type { Metadata } from "next";

import {
  getOrg,
  lookupCoworkChildren,
  lookupCoworkPeople,
  lookupCoworkTree,
  lookupMyCoworkSchedule,
  lookupMyCoworkTodos,
} from "@/features/orgs";
import { readLocale } from "@/lib/locale-server";
import { readTimeZone } from "@/lib/time-zone-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";

import { ApiUnreachable } from "../../../_components/api-unreachable";
import { coworkHref } from "../../../_components/cowork/types";
import { EmptyState } from "../../../_components/empty-state";
import { PageHeader } from "../../../_components/page-header";
import { RefusedRead } from "../../../_components/refused-read";
import { Children, Pages, ViewToggle, viewOf } from "./_components/children";
import { AgendaCards } from "./_components/items";
import { NewNode } from "./_components/new-node";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

type Params = {
  params: Promise<{ org: string }>;
  searchParams: Promise<{ view?: string; page?: string }>;
};

/**
 * The organization's Cowork home (mockup 14 screens 03 and 06): the
 * caller's schedule and to-dos from the whole Cowork, then its root
 * drawer, named for the organization, with what it holds in the view
 * chosen. The trash and the bots' memory are the column's, not cards. A
 * read the server refused or never answered is said, never shown as an
 * empty drawer.
 */
export default async function CoworkHome({ params, searchParams }: Params) {
  const [{ org }, query] = await Promise.all([params, searchParams]);
  const [locale, timeZone] = await Promise.all([readLocale(), readTimeZone()]);
  const t = translator(locale);

  const [found, children, permissions, schedule, todos, people, tree] =
    await Promise.all([
      getOrg(org),
      lookupCoworkChildren(org, "", query.page),
      checkPermissions(org, { write: { action: "iam:document.write" } }),
      lookupMyCoworkSchedule(org),
      lookupMyCoworkTodos(org),
      lookupCoworkPeople(org),
      lookupCoworkTree(org),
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
  const whole = !children.data.nextPageToken && !query.page;

  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={name}
        count={whole && nodes.length > 0 ? nodes.length : undefined}
      >
        {nodes.length > 0 && (
          <ViewToggle href={coworkHref(org)} view={view} t={t} />
        )}
        {mayWrite && nodes.length > 0 && (
          <NewNode org={org} parent="" parentName={name} />
        )}
      </PageHeader>

      <AgendaCards
        org={org}
        schedule={schedule.status === "ok" ? schedule.data.nodes : null}
        todos={todos.status === "ok" ? todos.data.nodes : null}
        people={people}
        t={t}
        locale={locale}
        timeZone={timeZone}
      />

      {nodes.length === 0 ? (
        <EmptyState
          icon={LayoutGrid}
          title={t("cowork.empty")}
          action={
            mayWrite && <NewNode org={org} parent="" parentName={name} first />
          }
        />
      ) : (
        <Children
          org={org}
          nodes={nodes}
          view={view}
          people={people}
          rooms={tree.status === "ok" ? tree.data.nodes : []}
          t={t}
          locale={locale}
          timeZone={timeZone}
        />
      )}
      <Pages
        href={coworkHref(org)}
        view={view}
        next={children.data.nextPageToken}
        pageToken={query.page}
        t={t}
      />
    </div>
  );
}
