"use client";

import { Blocks } from "@garam/design/cowork/blocks/blocks.tsx";
import { usePageComments } from "@garam/design/cowork/comments/use-page-comments.tsx";
import { CoworkProvider } from "@garam/design/cowork/env/env.tsx";
import type { Page, Role } from "@garam/design/cowork/port/model.ts";
import { Button } from "@garam/design/ui/button";
import { MessageCircle } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import {
  commentMethods,
  inTime,
  readSharedLines,
  readSharedPage,
} from "@/features/orgs/actions";
import type { CoworkSharedPage } from "@/features/orgs";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

import { LocalTime } from "@/components/local-time";
import { useHydrated } from "@/hooks/use-hydrated";
import { backingOff } from "@/lib/backing-off";

import { PageHeader } from "../page-header";
import { useCommentEnv, useOpenAt } from "./comment-env";
import { EditShared } from "./edit-shared";
import { useCoworkEnv } from "./env";
import { ExportMenu } from "./export-menu";
import { coworkHref } from "./links";

/** How often an open shared page is read again. */
export const SHARED_LIVE_MS = 5000;

export interface SharedViewProps {
  page: CoworkSharedPage;
  /** Who is signed in, absent where the session could not be read. */
  viewer?: { id: string; name: string };
  /** Whether the server serves conversations (ADR-0379). */
  commentsServed: boolean;
  /** A comment the address names, to open the page at. */
  comment?: string;
}

const newer = (a: CoworkSharedPage, b: CoworkSharedPage) =>
  a.version > b.version ||
  (a.version === b.version &&
    (a.commentsState?.revision ?? 0) > (b.commentsState?.revision ?? 0));

const changed = (a: CoworkSharedPage, b: CoworkSharedPage) =>
  newer(a, b) || (a.version === b.version && a.role !== b.role);

/**
 * The page as last read, with its lines: what the server drew, then
 * what a poll finds, one read at a time.
 */
function useShared(drawn: CoworkSharedPage) {
  const router = useRouter();
  const [held, setHeld] = useState(() => ({
    wire: drawn,
    page: readSharedLines(drawn),
  }));
  const latest = useRef(held);
  const take = useCallback((wire: CoworkSharedPage) => {
    if (!changed(wire, latest.current.wire)) return latest.current.page;
    latest.current = { wire, page: readSharedLines(wire, latest.current.page) };
    setHeld(latest.current);
    return latest.current.page;
  }, []);
  // Drawn anew after an edit of the person's own.
  useEffect(() => void take(drawn), [drawn, take]);

  const share = drawn.share;
  const read = useCallback(async (): Promise<Page> => {
    const reply = await inTime(readSharedPage(share));
    if (reply.ok) return take(reply.value);
    // Nothing of a page no longer shared stays on the screen.
    if (reply.status === 404) router.refresh();
    return latest.current.page;
  }, [share, take, router]);

  useEffect(() => {
    let reading = false;
    // A read that failed is read again, later with each failure.
    const turn = backingOff(read);
    const timer = setInterval(async () => {
      if (reading) return;
      reading = true;
      await turn();
      reading = false;
    }, SHARED_LIVE_MS);
    return () => clearInterval(timer);
  }, [read]);

  return { ...held, read, latest };
}

/**
 * A page shared with the person, as last read: its head, the editing of
 * it where they may, and its lines as the shared editor draws them, read
 * only, with the shared screens' comments over them.
 */
export function SharedView(props: SharedViewProps) {
  const { viewer, page: drawn } = props;
  const t = useTranslator();
  const locale = useLocale();
  const shared = useShared(drawn);
  const { wire, latest } = shared;
  const [openAt, openComment] = useOpenAt(props.comment);
  const port = useMemo(
    () => ({
      ...commentMethods({ share: drawn.share }, viewer?.id),
      roleOn: async (): Promise<Role> => latest.current.wire.role,
    }),
    [drawn.share, viewer?.id, latest],
  );
  const open = useCallback(
    (_page: string, comment: string) => openComment(comment),
    [openComment],
  );
  const comments = useCommentEnv(props.commentsServed ? port : undefined, open);
  // The person and the page's owner: the only readers a recipient is told
  // of, so the only ones @ offers.
  const people = useMemo(
    () => [
      ...(viewer ? [{ ...viewer, bot: false, you: true, owner: false }] : []),
      ...(drawn.owner === viewer?.id
        ? []
        : [
            {
              id: drawn.owner,
              name: drawn.ownerName,
              bot: false,
              you: false,
              owner: true,
            },
          ]),
    ],
    [viewer, drawn.owner, drawn.ownerName],
  );
  const extra = useMemo(
    () => ({
      comments,
      mentions: true,
      everyMember: false,
      // Unsent words are kept under who wrote them, so none without.
      signedIn: viewer && { person: viewer.id, org: drawn.org ?? "" },
    }),
    [comments, viewer, drawn.org],
  );
  const teams = useMemo(() => [], []);
  const env = useCoworkEnv(people, teams, undefined, extra);
  const href = `/console/documents/${encodeURIComponent(wire.share)}`;
  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={wire.name}
        description={
          wire.kind === "node"
            ? t("cowork.shared.fromOrg", { org: wire.orgName ?? "" })
            : t("cowork.shared.fromPerson", {
                name: wire.ownerName || t("people.formerMember"),
              })
        }
      >
        <ExportMenu href={`${href}/export`} />
        <EditShared
          share={wire.share}
          name={wire.name}
          version={wire.version}
          body={wire.body ?? ""}
          mayEdit={wire.role === "edit" || wire.role === "manage"}
          merges={wire.kind === "node"}
        />
      </PageHeader>
      <p className="text-sm text-muted-foreground">
        {t(`cowork.share.${wire.role}`)},{" "}
        {t("cowork.version", { version: wire.version })},{" "}
        <LocalTime value={wire.changedAt} locale={locale} />
      </p>
      <CoworkProvider env={env}>
        <SharedLines {...shared} openAt={openAt} />
      </CoworkProvider>
    </div>
  );
}

// Opens the list of conversations, which stands under it.
function Bubble({
  button,
  open,
  pressed,
  label,
  toggle,
}: {
  button: (element: HTMLButtonElement | null) => void;
  open: number;
  pressed: boolean;
  label: string;
  toggle: () => void;
}) {
  return (
    <div className="flex justify-end">
      <Button
        variant="ghost"
        size="sm"
        ref={button}
        aria-pressed={pressed}
        onClick={toggle}
        title={label}
        className="touch:h-11"
      >
        <MessageCircle aria-hidden className="size-4" />
        <span className="tabular-nums">{open || ""}</span>
        <span className="sr-only">{label}</span>
      </Button>
    </div>
  );
}

// The lines are read only, so no write is ever asked of them.
const unwritten = () => undefined;

function SharedLines({
  wire,
  page,
  read,
  latest,
  openAt,
}: ReturnType<typeof useShared> & { openAt?: { comment: string } }) {
  const t = useTranslator();
  const router = useRouter();
  const hydrated = useHydrated();
  const pages = useMemo(() => ({ [page.id]: page }), [page]);
  const door = useMemo(
    () => ({
      saved: async () => latest.current.page,
      reread: async () => void (await read()),
      openAt,
      // No task is made of a comment on a personal page's copy.
      makesTasks: wire.kind !== "copy",
    }),
    [latest, read, openAt, wire.kind],
  );
  // A page of the organization the share is of; a personal page's other
  // pages are not on the web.
  const go = (to: string) => {
    if (wire.org) router.push(coworkHref(wire.org, to));
  };
  const comments = usePageComments({
    page,
    pages,
    role: wire.role,
    current: true,
    saved: true,
    door,
    go,
  });
  // The editor's lines are drawn in the browser alone: their IDs are made
  // as the body is read, and would differ from the server's. The body's
  // Markdown is not shown meanwhile.
  const lines = !wire.body ? (
    <p className="text-sm text-muted-foreground">{t("cowork.noBody")}</p>
  ) : !hydrated ? (
    <p role="status" className="text-sm text-muted-foreground">
      {t("console.loading")}
    </p>
  ) : (
    <Blocks
      page={page}
      readOnly
      titleOf={() => undefined}
      actions={{
        go,
        setBlocks: unwritten,
        setView: unwritten,
        createPage: () => "",
        pickPage: unwritten,
        focusTitle: unwritten,
      }}
      botActions={{
        bots: [],
        ask: unwritten,
        takeBack: unwritten,
        taskStart: unwritten,
      }}
    />
  );
  return (
    <section aria-label={t("cowork.body")} className="flex flex-col gap-3">
      {comments && (
        <Bubble
          button={comments.bubbleRef}
          open={comments.open}
          pressed={comments.listOpen}
          label={comments.label}
          toggle={comments.toggleList}
        />
      )}
      <div className="min-w-0 rounded-lg border p-4 wrap-anywhere">
        {comments ? comments.over(lines) : lines}
      </div>
      {comments?.window}
    </section>
  );
}
