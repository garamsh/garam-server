"use client";

import type { CommentEnv } from "@garam/design/cowork/env/env.tsx";
import type { CoworkPort } from "@garam/design/cowork/port/port.ts";
import { useRouter } from "next/navigation";
import { useCallback, useMemo } from "react";

import { commentMethods, commentsServedOn } from "@/features/orgs/actions";

import { useCommentEnv } from "../cowork/comment-env";
import { conversationHref } from "../cowork/links";

/**
 * The comments a task's window replies through away from its page: in a
 * chat and in the Inbox. A page whose server serves no conversations
 * answers no role, so its window has no reply box.
 */
export function useTaskComments(
  org: string,
  person: string,
  pages: Pick<CoworkPort, "roleOn">,
): CommentEnv | undefined {
  const router = useRouter();
  const open = useCallback(
    (page: string, comment: string) =>
      router.push(conversationHref({ org, page }, comment)),
    [org, router],
  );
  const port = useMemo(
    () => ({
      ...commentMethods({ org }, person),
      roleOn: async (page: string) =>
        (await commentsServedOn(org, page)) ? pages.roleOn(page) : null,
    }),
    [org, person, pages],
  );
  return useCommentEnv(port, open);
}
