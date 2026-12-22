"use client";

import { CommentBox } from "@garam/design/cowork/comments/box.tsx";
import { Unreached } from "@garam/design/cowork/comments/conversation.tsx";
import { whyNot } from "@garam/design/cowork/comments/env.ts";
import { SaidBy } from "@garam/design/cowork/comments/said.tsx";
import { plain } from "@garam/design/cowork/editor/blocks.ts";
import { inlineIn } from "@garam/design/cowork/editor/inline.ts";
import { useEnv } from "@garam/design/cowork/env/env.tsx";
import type { Comment, Role } from "@garam/design/cowork/port/model.ts";
import { useEffect, useState } from "react";

/**
 * The reply box of the task beside the list, as the shared task window
 * has it: what is said here is a comment about the task's page as a
 * whole (ADR-0379 decision 10). There is none for someone who may not
 * comment on that page, or while that is not known.
 */
export function TaskReply({ page }: { page: string }) {
  const { comments } = useEnv();
  const [sent, setSent] = useState<Comment>();
  const [role, setRole] = useState<Role | null>(null);
  const roles = comments?.port;
  useEffect(() => {
    if (!roles) return;
    let current = true;
    roles.roleOn(page).then(
      (role) => current && setRole(role),
      () => current && setRole(null),
    );
    return () => {
      current = false;
    };
  }, [roles, page]);
  if (!comments || role === null || role === "view") return null;
  const { t, port } = comments;
  return (
    <div className="flex min-w-0 flex-col gap-2">
      {sent && (
        <SaidBy comment={sent}>
          <p className="wrap-anywhere whitespace-pre-wrap">
            {plain(inlineIn(sent.body).replace(/<br>/g, "\n"))}
          </p>
          <Unreached comment={sent} />
        </SaidBy>
      )}
      <CommentBox
        about={`page/${page}`}
        store={port}
        label={t("comment.reply")}
        sendLabel={t("comment.send")}
        send={async (body) => {
          try {
            setSent(await port.addComment(page, { body }));
            return undefined;
          } catch (error) {
            return whyNot(error);
          }
        }}
      />
    </div>
  );
}
