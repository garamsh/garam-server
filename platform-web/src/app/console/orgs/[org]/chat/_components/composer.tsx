"use client";

import {
  useActionState,
  useEffect,
  useEffectEvent,
  useRef,
  useState,
  useTransition,
} from "react";

import {
  postChatMessage,
  replyStore,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { isUnsent } from "@/lib/unsent-action";
import { MessageBox } from "@garam/design/chat/message-box.tsx";
import { ChatQuote } from "@garam/design/chat/quote.tsx";
import { Button } from "@garam/design/ui/button";
import { RotateCw } from "lucide-react";
import { useRouter } from "next/navigation";

import { arrived, newRequestId, type Sent } from "./arrived";
import { useReplying } from "./reply";

const initialState: RegistrationState = { status: "idle" };

type Unsure = Sent & { repliedTo: string | null };

/**
 * Where the caller writes to the open conversation. Enter sends and
 * Shift+Enter breaks the line; the box empties once the message is
 * kept, and a refusal is said over it with what was written left in
 * place. A message whose sending was never answered is looked for in the
 * conversation, and where it is not found it stands over the box until
 * it is, or the reader sends it again, under the name it was first sent
 * with, so that the server keeps it once. The name is kept beside the
 * draft, so the same words sent after a reload or a change of chat go
 * under it too, until the words are edited.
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
  // The name of the send whose words the browser may still hold.
  const sentKey = key && `${key} request`;
  const dropName = () => {
    if (sentKey) replyStore.dropReply(sentKey).catch(() => {});
  };
  const nameOf = async (body: string, repliedTo: string | null) => {
    if (!sentKey) return null;
    try {
      const held = JSON.parse(await replyStore.readReply(sentKey)) as Unsure;
      return held.body === body && held.repliedTo === repliedTo
        ? held.requestId
        : null;
    } catch {
      return null;
    }
  };
  const keep = (text: string) => {
    if (!key) return;
    const done = text
      ? replyStore.keepReply(key, text)
      : replyStore.dropReply(key);
    // Where the browser refuses, the words stay in the box alone.
    done.catch(() => {});
  };
  const router = useRouter();
  const [unsure, setUnsure] = useState<Unsure[]>([]);
  const forget = (requestId: string) =>
    setUnsure((held) => held.filter((one) => one.requestId !== requestId));
  // What is done once the conversation holds `body`.
  const settled = (body: string, repliedTo: string | null) => {
    dropName();
    // What was typed meanwhile stays.
    setDraft((now) => (now === body ? "" : now));
    quote((now) => (now?.id === repliedTo ? undefined : now));
    // The box may be gone by now, its chat left for another.
    if (key) {
      void replyStore.readReply(key).then((kept) => {
        if (kept === body) keep("");
      });
    }
  };
  const look = async (one: Unsure) => {
    const found = await arrived(org, one);
    if (found) {
      forget(one.requestId);
      settled(one.body, one.repliedTo);
      router.refresh();
    }
    return found;
  };
  // Whether the sending was answered.
  const post = async (was: RegistrationState, data: FormData) => {
    try {
      const answer = await postChatMessage(was, data);
      return answer.status === "unanswered" ? null : answer;
    } catch (error) {
      if (!isUnsent(error)) throw error;
      return null;
    }
  };
  const [state, action, pending] = useActionState(
    async (was: RegistrationState, data: FormData) => {
      const body = String(data.get("body"));
      const repliedTo = data.get("repliedTo") as string | null;
      const requestId =
        unsure.find((one) => one.body === body && one.repliedTo === repliedTo)
          ?.requestId ??
        (await nameOf(body, repliedTo)) ??
        newRequestId();
      data.set("requestId", requestId);
      const one = { to, body, requestId, repliedTo };
      // Kept before the send, which a reload may cut short.
      if (sentKey) {
        replyStore.keepReply(sentKey, JSON.stringify(one)).catch(() => {});
      }
      const answer = await post(was, data);
      if (answer) {
        if (answer.status === "done") {
          forget(requestId);
          settled(body, repliedTo);
        }
        return answer;
      }
      forget(requestId);
      setUnsure((held) => [...held, one]);
      setDraft((now) => (now === body ? "" : now));
      await look(one);
      return initialState;
    },
    initialState,
  );
  // Never sends by itself: a press does, and the server keeps a message
  // that had arrived after all only once.
  const [again, sendAgain, sendingAgain] = useActionState(
    async (_: RegistrationState, one: Unsure) => {
      const data = new FormData();
      data.set("org", org);
      data.set("to", one.to);
      data.set("body", one.body);
      data.set("requestId", one.requestId);
      if (one.repliedTo) data.set("repliedTo", one.repliedTo);
      const answer = await post(initialState, data);
      if (!answer) {
        await look(one);
        return initialState;
      }
      if (answer.status === "done") {
        forget(one.requestId);
        settled(one.body, one.repliedTo);
      }
      return answer;
    },
    initialState,
  );
  const [, startLooking] = useTransition();
  const lookAgain = useEffectEvent(() =>
    startLooking(async () => {
      for (const one of unsure) await look(one);
    }),
  );
  useEffect(() => {
    const back = () => lookAgain();
    window.addEventListener("online", back);
    return () => window.removeEventListener("online", back);
  }, []);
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
      {[state, again].map(
        (said, index) =>
          said.status === "error" && (
            <p key={index} role="alert" className="text-sm text-destructive">
              {said.message}
            </p>
          ),
      )}
      {unsure.map((one) => (
        <div
          key={one.requestId}
          role="status"
          className="flex flex-col items-end gap-1 text-right"
        >
          <p className="line-clamp-4 whitespace-pre-wrap">{one.body}</p>
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            {t("chat.unconfirmed")}
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="max-md:h-11"
              disabled={sendingAgain}
              onClick={() => startLooking(() => sendAgain(one))}
            >
              <RotateCw aria-hidden />
              {t("chat.sendAgain")}
            </Button>
          </div>
        </div>
      ))}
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
          dropName();
        }}
        aria-label={placeholder}
        placeholder={placeholder}
        suggestion={
          suggestion && { ...suggestion, hint: t("chat.takeSuggestion") }
        }
        take={(text) => {
          setDraft(text);
          keep(text);
          dropName();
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
