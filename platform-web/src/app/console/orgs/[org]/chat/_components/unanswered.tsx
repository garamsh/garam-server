"use client";

import { RotateCw } from "lucide-react";
import Link from "next/link";
import { useActionState, useEffect, useState } from "react";

import {
  postChatMessage,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { ChatMark } from "../../../../_components/chat-rows";
import { ANSWER_MS } from "./answer-wait";

const idle: RegistrationState = { status: "idle" };

/**
 * What stands under a message of the reader's the bot has not answered.
 * A bot known to be working or starting is waited for, for five minutes;
 * after that, where it is not, or where no answer is coming, it is said
 * that none came, why where the server told, and the message can be sent
 * again, as one that answers this one so this one's mark goes.
 */
export function Unanswered({
  org,
  id,
  to,
  name,
  body,
  sentAt,
  now,
  working,
  lost = false,
  quiet = false,
  reason,
  settingsHref,
  mayPost,
}: {
  org: string;
  /** The message's own identifier. */
  id: string;
  to: string;
  name: string;
  /** The message as it was written, which is what is sent again. */
  body: string;
  sentAt: string;
  now: string;
  working: boolean;
  /** Whether no answer is coming, however lately it was sent. */
  lost?: boolean;
  /** Whether a later message already shows the bot being waited for. */
  quiet?: boolean;
  reason: string | null;
  /** The bot's own page, where its settings are what would mend it. */
  settingsHref: string | null;
  mayPost: boolean;
}) {
  const t = useTranslator();
  const [late, setLate] = useState(
    Date.parse(now) - Date.parse(sentAt) >= ANSWER_MS,
  );
  useEffect(() => {
    if (late) return;
    const left = Date.parse(sentAt) + ANSWER_MS - Date.now();
    const timer = window.setTimeout(() => setLate(true), Math.max(0, left));
    return () => window.clearTimeout(timer);
  }, [late, sentAt]);
  const [state, send, pending] = useActionState(postChatMessage, idle);

  if (working && !late && !lost) {
    if (quiet) return null;
    return (
      <li>
        <div role="status" className="flex items-center gap-2.5">
          <ChatMark grn={to} name={name} size={32} />
          <span className="sr-only">{t("chat.answering", { name })}</span>
          <span aria-hidden className="flex gap-1">
            <Dot />
            <Dot className="[animation-delay:200ms]" />
            <Dot className="[animation-delay:400ms]" />
          </span>
        </div>
      </li>
    );
  }
  return (
    <li
      // What was long lost is read in its place, not announced.
      role={lost ? undefined : "status"}
      className="-mt-3 flex flex-col items-end gap-1 text-right text-xs text-muted-foreground"
    >
      <p>
        {t("chat.noAnswer")} {reason}
      </p>
      <div className="flex flex-wrap justify-end gap-1">
        {settingsHref && (
          <Button asChild variant="ghost" size="sm" className="max-md:h-11">
            <Link href={settingsHref}>{t("chat.botSettings")}</Link>
          </Button>
        )}
        {mayPost && (
          <form action={send}>
            <input type="hidden" name="org" value={org} />
            <input type="hidden" name="to" value={to} />
            <input type="hidden" name="body" value={body} />
            <input type="hidden" name="repliedTo" value={id} />
            <Button
              type="submit"
              variant="outline"
              size="sm"
              disabled={pending}
              className="max-md:h-11"
            >
              <RotateCw aria-hidden />
              {t("chat.sendAgain")}
            </Button>
          </form>
        )}
      </div>
      {state.status === "error" && (
        <p role="alert" className="text-destructive">
          {state.message}
        </p>
      )}
    </li>
  );
}

function Dot({ className = "" }: { className?: string }) {
  return (
    <span
      className={`size-1.5 animate-pulse rounded-full bg-muted-foreground ${className}`}
    />
  );
}
