import type { Metadata } from "next";
import { notFound } from "next/navigation";

import {
  lookupCoworkPage,
  lookupCoworkPageBacklinks,
  lookupCoworkPageTree,
  lookupCoworkPeople,
  lookupCoworkPinnedPages,
  lookupCoworkSharing,
  lookupCoworkTeams,
  servesPageComments,
} from "@/features/orgs";
import { tasksServed } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { UnlessUnwritten } from "../../../../_components/cowork/closed-page";
import { CoworkScreen } from "../../../../_components/cowork/screen";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

/**
 * One page of the organization's Cowork on the shared screens
 * (ADR-0370): its lines, its properties, the pages inside it, who it is
 * shared with and its history, with what links it and what is said
 * about it, opened at the conversation `?comment=` names.
 */
export default async function CoworkNodePage({
  params,
  searchParams,
}: {
  params: Promise<{ org: string; node: string }>;
  searchParams: Promise<{ comment?: string | string[] }>;
}) {
  const { org, node: id } = await params;
  const { comment } = await searchParams;
  const t = translator(await readLocale());
  const [found, tree, permissions, people, timeZone, tasks] = await Promise.all(
    [
      lookupCoworkPage(org, id),
      lookupCoworkPageTree(org),
      checkPermissions(org, { write: { action: "iam:document.write" } }),
      lookupCoworkPeople(org),
      readTimeZone(),
      tasksServed(),
    ],
  );
  const said = (body: React.ReactNode) => (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("cowork.title")} />
      {body}
    </div>
  );
  if (found.status === "unreachable" || tree.status === "unreachable") {
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (found.status === "forbidden" || tree.status === "forbidden") {
    return said(
      <UnlessUnwritten>
        <RefusedRead subject={t("cowork.subject")} />
      </UnlessUnwritten>,
    );
  }
  if (found.status !== "ok") notFound();

  const [sharing, comments, backlinks, pins, teams] = await Promise.all([
    lookupCoworkSharing(org, id),
    servesPageComments(org, id),
    lookupCoworkPageBacklinks(org, id),
    lookupCoworkPinnedPages(org),
    lookupCoworkTeams(org),
  ]);
  return (
    <CoworkScreen
      key={id}
      org={org}
      page={found.data}
      tree={tree.status === "ok" ? tree.data.pages : []}
      people={people}
      teams={teams}
      timeZone={timeZone}
      tasks={tasks}
      mayWrite={permissions.get("write") !== "denied"}
      commentsServed={comments}
      comment={typeof comment === "string" ? comment : undefined}
      sharing={sharing.status === "ok" ? sharing.data : null}
      backlinks={backlinks.status === "ok" ? backlinks.data.pages : []}
      pinned={
        pins.status === "ok" && pins.data.pages.some((pin) => pin.id === id)
      }
    />
  );
}
