"use client";

import type { CommentEnv } from "@garam/design/cowork/env/env.tsx";
import type { CommentWord } from "@garam/design/cowork/comments/words.ts";
import type {
  CommentPort,
  CoworkPort,
} from "@garam/design/cowork/port/port.ts";
import { useRouter } from "next/navigation";
import { useCallback, useMemo, useState } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { conversationHref } from "./links";

/**
 * What the shared comment screens ask of the console over a port,
 * undefined where the server serves no conversations. `open` goes to a
 * conversation on a page.
 */
export function useCommentEnv(
  port:
    (Omit<CommentPort, "openComment"> & Pick<CoworkPort, "roleOn">) | undefined,
  open: CommentPort["openComment"],
): CommentEnv | undefined {
  const translate = useTranslator();
  return useMemo(
    () =>
      port && {
        port: { ...port, openComment: open },
        t: (word: CommentWord, vars?: Record<string, string | number>) =>
          translate(`cowork.${word}`, vars),
      },
    [port, open, translate],
  );
}

/**
 * The comment to open the page at: the one the address names, or one
 * asked for on the page itself. Another object opens it again.
 */
export function useOpenAt(
  named: string | undefined,
): [{ comment: string } | undefined, (comment: string) => void] {
  const [seen, setSeen] = useState(named);
  const [openAt, setOpenAt] = useState(named ? { comment: named } : undefined);
  if (seen !== named) {
    setSeen(named);
    setOpenAt(named ? { comment: named } : undefined);
  }
  const open = useCallback((comment: string) => setOpenAt({ comment }), []);
  return [openAt, open];
}

/**
 * Goes to a conversation from a page: one on the page itself opens here,
 * another's at its own address.
 */
export function useGoToComment(
  here: { org: string; page: string },
  open: (comment: string) => void,
): CommentPort["openComment"] {
  const router = useRouter();
  const { org, page } = here;
  return useCallback(
    (of: string, comment: string) => {
      if (of === page) open(comment);
      else router.push(conversationHref({ org, page: of }, comment));
    },
    [org, page, open, router],
  );
}
