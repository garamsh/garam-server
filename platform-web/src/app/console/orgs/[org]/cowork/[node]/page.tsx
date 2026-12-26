import type { Metadata } from "next";
import { notFound } from "next/navigation";

import {
  lookupCoworkPage,
  lookupCoworkPageBacklinks,
  lookupCoworkPageTree,
  lookupCoworkPeople,
  lookupCoworkPinnedPages,
  lookupCoworkRoomMessages,
  lookupCoworkSharing,
  lookupCoworkTeams,
  servesPageComments,
} from "@/features/orgs";
import { tasksServed } from "@/features/orgs/actions";
import { readLocale } from "@/lib/locale-server";
import {
  GaramApiError,
  GaramContractError,
  GaramUnreachableError,
} from "@/lib/garam";
import { translator } from "@/lib/messages";
import { checkPermissions } from "@/lib/permission-check";
import { readTimeZone } from "@/lib/time-zone-server";

import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { UnlessUnwritten } from "../../../../_components/cowork/closed-page";
import { CoworkScreen } from "../../../../_components/cowork/screen";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";

/**
 * A read the page only adds to what it draws: one that fails leaves
 * `missing` in its place. A missing page and a refused session are not
 * failures of the read, and travel on.
 */
async function beside<T>(read: Promise<T>, missing: T): Promise<T> {
  try {
    return await read;
  } catch (error) {
    if (
      error instanceof GaramApiError ||
      error instanceof GaramContractError ||
      error instanceof GaramUnreachableError
    ) {
      return missing;
    }
    throw error;
  }
}

const UNREAD = { status: "unreachable" } as const;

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
  // Only what rests on the page's kind waits for the page.
  const [
    found,
    tree,
    permissions,
    people,
    timeZone,
    tasks,
    comments,
    backlinks,
    pins,
    teams,
  ] = await Promise.all([
    lookupCoworkPage(org, id),
    lookupCoworkPageTree(org),
    checkPermissions(org, { write: { action: "iam:document.write" } }),
    beside(lookupCoworkPeople(org), []),
    readTimeZone(),
    tasksServed(),
    beside(servesPageComments(org, id), false),
    beside(lookupCoworkPageBacklinks(org, id), UNREAD),
    beside(lookupCoworkPinnedPages(org), UNREAD),
    beside(lookupCoworkTeams(org), []),
  ]);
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

  const { kind } = found.data;
  const [sharing, messages] = await Promise.all([
    // Only a page is shared (ADR-0299): the server refuses the read for
    // any other kind.
    kind === "page" ? beside(lookupCoworkSharing(org, id), UNREAD) : null,
    kind === "chat_room"
      ? beside(lookupCoworkRoomMessages(org, id), UNREAD)
      : null,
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
      sharing={sharing?.status === "ok" ? sharing.data : null}
      messages={messages?.status === "ok" ? messages.data : null}
      backlinks={backlinks.status === "ok" ? backlinks.data.pages : []}
      pinned={
        pins.status === "ok" && pins.data.pages.some((pin) => pin.id === id)
      }
    />
  );
}
