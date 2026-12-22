"use client";

import { ArrowUp } from "lucide-react";
import { useActionState, useEffect, useRef, useState } from "react";

import {
  postChatMessage,
  replyStore,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";
import { Textarea } from "@garam/design/ui/textarea";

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
}: {
  org: string;
  /** Who writes; null where the session was not read. */
  me: string | null;
  to: string;
  placeholder: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const form = useRef<HTMLFormElement>(null);
  const [draft, setDraft] = useState("");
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
    <form ref={form} action={action} className="flex flex-col gap-2">
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="to" value={to} />
      {state.status === "error" && (
        <p role="alert" className="text-sm text-destructive">
          {state.message}
        </p>
      )}
      <div className="flex flex-col rounded-composer border bg-card py-2.5 pr-2.5 pl-3.5 shadow-xs focus-within:border-ring">
        <Textarea
          name="body"
          required
          maxLength={32768}
          rows={1}
          variant="bare"
          value={draft}
          onChange={(event) => {
            setDraft(event.target.value);
            keep(event.target.value);
          }}
          aria-label={placeholder}
          placeholder={placeholder}
          className="max-h-40 min-h-10"
          onKeyDown={(event) => {
            if (
              event.key === "Enter" &&
              !event.shiftKey &&
              !event.nativeEvent.isComposing &&
              // Safari reports the Enter that ends a composition with
              // isComposing already false and this key code.
              event.keyCode !== 229
            ) {
              event.preventDefault();
              if (sendable) form.current?.requestSubmit();
            }
          }}
        />
        <Button
          type="submit"
          size="icon"
          disabled={!sendable}
          aria-label={pending ? t("chat.sending") : t("chat.send")}
          title={t("chat.send")}
          className="self-end max-md:size-11"
        >
          <ArrowUp aria-hidden />
        </Button>
      </div>
    </form>
  );
}
