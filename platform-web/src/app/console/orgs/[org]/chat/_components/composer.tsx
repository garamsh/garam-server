"use client";

import { useActionState, useEffect, useRef, useState } from "react";

import {
  postChatMessage,
  replyStore,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { MessageBox } from "@garam/design/chat/message-box.tsx";
import { ChatQuote } from "@garam/design/chat/quote.tsx";

import { useReplying } from "./reply";

const initialState: RegistrationState = { status: "idle" };

/**
 * Where the caller writes to the open conversation. Enter sends and
 * Shift+Enter breaks the line; the box empties once the message is
 * kept, and a refusal is said over it with what was written left in
 * place.
 */
export function Composer({
  org,
  me,
  to,
  placeholder,
  suggestion,
}: {
  org: string;
  /** Who writes; null where the session was not read. */
  me: string | null;
  to: string;
  placeholder: string;
  /** What the bot's engine suggests the caller says after message `of`. */
  suggestion?: { of: string; text: string };
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [draft, setDraft] = useState("");
  const { quoting, quote } = useReplying();
  const form = useRef<HTMLFormElement>(null);
  // Choosing what to reply to is followed by writing the reply.
  useEffect(() => {
    if (quoting) form.current?.querySelector("textarea")?.focus();
  }, [quoting]);
  // What is written and not sent is kept in this browser, for each
  // chat of each person, and dropped at sign-out.
  const key = me && `${me} ${org} chat/${to}`;
  useEffect(() => {
    if (!key) return;
    let current = true;
    replyStore.readReply(key).then(
      (kept) => {
        if (current && kept) setDraft((now) => now || kept);
      },
      // A browser that keeps nothing for this site kept nothing.
      () => {},
    );
    return () => {
      current = false;
    };
  }, [key]);
  const keep = (text: string) => {
    if (!key) return;
    const done = text
      ? replyStore.keepReply(key, text)
      : replyStore.dropReply(key);
    // Where the browser refuses, the words stay in the box alone.
    done.catch(() => {});
  };
  const [state, action, pending] = useActionState(
    async (was: RegistrationState, data: FormData) => {
      const answer = await postChatMessage(was, data);
      if (answer.status === "done") {
        // What was typed meanwhile stays.
        const sent = data.get("body");
        setDraft((now) => (now === sent ? "" : now));
        const replied = data.get("repliedTo");
        quote((now) => (now?.id === replied ? undefined : now));
        // The box may be gone by now, its chat left for another.
        if (key) {
          void replyStore.readReply(key).then((kept) => {
            if (kept === sent) keep("");
          });
        }
      }
      return answer;
    },
    initialState,
  );
  const sendable = hydrated && !pending && draft.trim() !== "";
  return (
    <form
      ref={form}
      action={action}
      className="flex flex-col gap-2"
      data-draft-kept={key ? "" : undefined}
    >
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="to" value={to} />
      {quoting && <input type="hidden" name="repliedTo" value={quoting.id} />}
      {state.status === "error" && (
        <p role="alert" className="text-sm text-destructive">
          {state.message}
        </p>
      )}
      <MessageBox
        above={
          quoting && (
            <ChatQuote
              author={quoting.author}
              text={quoting.text}
              className="mt-0.5 mb-2.5"
              remove={{
                label: t("chat.unreply"),
                press: () => quote(undefined),
              }}
            />
          )
        }
        name="body"
        required
        maxLength={32768}
        rows={1}
        value={draft}
        onChange={(event) => {
          setDraft(event.target.value);
          keep(event.target.value);
        }}
        aria-label={placeholder}
        placeholder={placeholder}
        suggestion={
          suggestion && { ...suggestion, hint: t("chat.takeSuggestion") }
        }
        take={(text) => {
          setDraft(text);
          keep(text);
        }}
        send={{
          label: pending ? t("chat.sending") : t("chat.send"),
          title: t("chat.send"),
          disabled: !sendable,
        }}
      />
    </form>
  );
}
