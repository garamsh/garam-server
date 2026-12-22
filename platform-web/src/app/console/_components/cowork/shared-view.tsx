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
import { useTranslator } from "@/lib/messages/locale-context";

import { useCommentEnv, useOpenAt } from "./comment-env";
import { useCoworkEnv } from "./env";
import { coworkHref } from "./links";

/** How often an open shared page is read again for what others wrote. */
export const SHARED_LIVE_MS = 5000;

export interface SharedViewProps {
  page: CoworkSharedPage;
  /** Who is signed in. */
  viewer: { id: string; name: string };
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
 * The page as last read, with its lines: what the server drew, then what
 * a poll finds, one read at a time.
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
    const timer = setInterval(async () => {
      if (reading) return;
      reading = true;
      // A read that failed is read again at the next turn.
      await read().catch(() => undefined);
      reading = false;
    }, SHARED_LIVE_MS);
    return () => clearInterval(timer);
  }, [read]);

  return { ...held, read, latest };
}

/**
 * A page shared with the person: its lines as the shared editor draws
 * them, read only, with the shared screens' comments over them.
 */
export function SharedView(props: SharedViewProps) {
  const { viewer, page: drawn } = props;
  const [openAt, openComment] = useOpenAt(props.comment);
  const role = drawn.role;
  const port = useMemo(
    () => ({
      ...commentMethods({ share: drawn.share }),
      roleOn: async (): Promise<Role> => role,
    }),
    [drawn.share, role],
  );
  const open = useCallback(
    (_page: string, comment: string) => openComment(comment),
    [openComment],
  );
  const comments = useCommentEnv(props.commentsServed ? port : undefined, open);
  const people = useMemo(
    () => [
      { ...viewer, bot: false, you: true, owner: false },
      ...(drawn.owner === viewer.id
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
      signedIn: { person: viewer.id, org: drawn.org ?? "" },
    }),
    [comments, viewer.id, drawn.org],
  );
  const teams = useMemo(() => [], []);
  const env = useCoworkEnv(people, teams, undefined, extra);
  return (
    <CoworkProvider env={env}>
      <SharedLines {...props} openAt={openAt} />
    </CoworkProvider>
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
  page: drawn,
  openAt,
}: SharedViewProps & { openAt?: { comment: string } }) {
  const t = useTranslator();
  const router = useRouter();
  const { wire, page, read, latest } = useShared(drawn);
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
  const lines = wire.body ? (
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
  ) : (
    <p className="text-sm text-muted-foreground">{t("cowork.noBody")}</p>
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
