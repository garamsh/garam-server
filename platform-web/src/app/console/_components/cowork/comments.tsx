"use client";

import { useActionState, useState } from "react";

import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";

import {
  changeSharedPage,
  commentCoworkNode,
  commentSharedPage,
  type RegistrationState,
} from "@/features/orgs/actions";
import type { CoworkComment } from "@/features/orgs";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

import { ActionDialog } from "../action-dialog";

const idle: RegistrationState = { status: "idle" };
const done = (state: RegistrationState) => state.status === "done";

/**
 * What is said about a shared page, the oldest first, and a box to say
 * more: as a member of the organization (`org` and `id`), or as one it
 * is shared with (`share`).
 */
export function Comments({
  comments,
  target,
  mayComment = true,
}: {
  comments: CoworkComment[];
  target: { org: string; id: string } | { share: string };
  /** Whether the box to say more is offered. */
  mayComment?: boolean;
}) {
  const t = useTranslator();
  const action = "share" in target ? commentSharedPage : commentCoworkNode;
  const [state, formAction, pending] = useActionState(action, idle);
  const [draft, setDraft] = useState("");
  return (
    <section aria-label={t("cowork.comments")} className="flex flex-col gap-3">
      <h2 className="text-sm font-medium">{t("cowork.comments")}</h2>
      {comments.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t("cowork.comments.none")}
        </p>
      ) : (
        <ul className="flex flex-col gap-2">
          {comments.map((c) => (
            <li key={c.id} className="rounded-md border p-3 text-sm">
              <p className="font-medium">
                {(c.bot
                  ? t("cowork.share.botNamed", { name: c.name })
                  : c.name) || c.author}
              </p>
              <p className="whitespace-pre-wrap">{c.body}</p>
            </li>
          ))}
        </ul>
      )}
      {mayComment && (
        <form
          action={(data) => {
            formAction(data);
            setDraft("");
          }}
          className="flex flex-col gap-2"
        >
          {"share" in target ? (
            <input type="hidden" name="share" value={target.share} />
          ) : (
            <>
              <input type="hidden" name="org" value={target.org} />
              <input type="hidden" name="id" value={target.id} />
            </>
          )}
          <Textarea
            name="body"
            rows={3}
            maxLength={8192}
            aria-label={t("cowork.comments.write")}
            placeholder={t("cowork.comments.write")}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
          />
          {state.status === "error" && state.message && (
            <Refusal>{state.message}</Refusal>
          )}
          <div>
            <Button type="submit" disabled={pending || draft.trim() === ""}>
              {pending ? t("cowork.pending") : t("cowork.comments.send")}
            </Button>
          </div>
        </form>
      )}
    </section>
  );
}

/**
 * Changes the body of a page shared with the person to edit, over the
 * version it was drawn from: an organization's page merges it, and a
 * personal page's copy refuses it where it changed since (ADR-0299).
 */
export function EditShared({
  share,
  name,
  version,
  body,
}: {
  share: string;
  name: string;
  version: number;
  body: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  return (
    <ActionDialog
      trigger={<Button disabled={!hydrated}>{t("cowork.edit")}</Button>}
      title={name}
      action={changeSharedPage}
      initialState={idle}
      fields={{ share, version }}
      confirmLabel={t("cowork.save")}
      dismissLabel={t("cowork.dismiss")}
      pendingLabel={t("cowork.pending")}
      done={done}
    >
      {() => (
        <label className="flex flex-col gap-1">
          <span>{t("cowork.body")}</span>
          <Textarea
            name="body"
            rows={14}
            maxLength={131072}
            defaultValue={body}
          />
        </label>
      )}
    </ActionDialog>
  );
}
