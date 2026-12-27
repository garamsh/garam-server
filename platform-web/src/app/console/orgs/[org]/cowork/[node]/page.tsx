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

import { answered } from "../../../../_components/answered";
import { ApiUnreachable } from "../../../../_components/api-unreachable";
import { UnlessUnwritten } from "../../../../_components/cowork/closed-page";
import { CoworkScreen } from "../../../../_components/cowork/screen";
import { Refused } from "../../../../_components/loss";
import { PageHeader } from "../../../../_components/page-header";
import { RefusedRead } from "../../../../_components/refused-read";
import { Remembered } from "../../../../_components/remembered";
import { stamp } from "../../../../_components/stamp";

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

/**
 * A read the page does not wait for. It never fails: what it would say
 * of the page or the session, the reads that are waited for say too.
 */
function later<T>(read: Promise<T>, missing: T): Promise<T> {
  return read.catch(() => missing);
}

const UNREAD = { status: "unreachable" } as const;

/** Head metadata for the Cowork route, in the request's language. */
export async function generateMetadata(): Promise<Metadata> {
  return { title: translator(await readLocale())("cowork.pageTitle") };
}

/** How long the browser may draw the screen again from memory. */
export const unstable_dynamicStaleTime = 1800;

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
  const { org, node } = await params;
  const { comment } = await searchParams;
  async function again() {
    "use server";
    return answered(view(org, node, comment, true));
  }
  return (
    <Remembered stamp={stamp()} again={again}>
      {await answered(view(org, node, comment))}
    </Remembered>
  );
}

async function view(
  org: string,
  id: string,
  comment: string | string[] | undefined,
  // Read behind a page on show, where an outage answers nothing: the
  // page, and what is being written on it, stays.
  behind = false,
) {
  const t = translator(await readLocale());
  // The reads that only stand beside the page are not waited for: the
  // screen draws the page first.
  const backlinks = later(lookupCoworkPageBacklinks(org, id), UNREAD).then(
    (read) => (read.status === "ok" ? read.data.pages : []),
  );
  const pinned = later(lookupCoworkPinnedPages(org), UNREAD).then(
    (read) =>
      read.status === "ok" && read.data.pages.some((pin) => pin.id === id),
  );
  const teams = later(lookupCoworkTeams(org), []);
  // The tree is by far the slowest read here, and the page's words need
  // none of it, so the screen does not wait for it.
  const treeRead = later(lookupCoworkPageTree(org), UNREAD);
  const [found, permissions, people, timeZone, tasks, comments] =
    await Promise.all([
      lookupCoworkPage(org, id),
      checkPermissions(org, { write: { action: "iam:document.write" } }),
      beside(lookupCoworkPeople(org), []),
      readTimeZone(),
      tasksServed(),
      beside(servesPageComments(org, id), false),
    ]);
  const said = (body: React.ReactNode) => (
    <div className="flex flex-col gap-6">
      <PageHeader title={t("cowork.title")} />
      {body}
    </div>
  );
  // Behind a page on show, a tree that was not read keeps what is there.
  const held = behind ? await treeRead : null;
  if (found.status === "unreachable" || held?.status === "unreachable") {
    if (behind) return null;
    return said(<ApiUnreachable subject={t("cowork.subject")} />);
  }
  if (found.status === "forbidden" || held?.status === "forbidden") {
    return said(
      <>
        <Refused />
        <UnlessUnwritten>
          <RefusedRead subject={t("cowork.subject")} />
        </UnlessUnwritten>
      </>,
    );
  }
  if (found.status !== "ok") notFound();

  const { kind } = found.data;
  // Only a page is shared (ADR-0299): the server refuses the read for
  // any other kind.
  const sharing =
    kind === "page"
      ? later(lookupCoworkSharing(org, id), UNREAD).then((read) =>
          read.status === "ok" ? read.data : null,
        )
      : null;
  const messages =
    kind === "chat_room"
      ? await beside(lookupCoworkRoomMessages(org, id), UNREAD)
      : null;
  // The page above gives this one its properties: they are not to move
  // in under the words once the tree comes.
  const above = found.data.parent
    ? await beside(lookupCoworkPage(org, found.data.parent), UNREAD)
    : null;
  return (
    <CoworkScreen
      key={id}
      org={org}
      page={found.data}
      tree={treeRead.then((read) =>
        read.status === "ok" ? read.data.pages : null,
      )}
      near={above?.status === "ok" ? [above.data] : []}
      people={people}
      teams={teams}
      timeZone={timeZone}
      tasks={tasks}
      mayWrite={permissions.get("write") !== "denied"}
      commentsServed={comments}
      comment={typeof comment === "string" ? comment : undefined}
      sharing={sharing}
      messages={messages?.status === "ok" ? messages.data : null}
      backlinks={backlinks}
      pinned={pinned}
    />
  );
}
