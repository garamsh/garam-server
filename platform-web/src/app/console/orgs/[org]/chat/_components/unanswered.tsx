"use client";

import { RotateCw } from "lucide-react";
import Link from "next/link";
import { useActionState, useEffect, useState } from "react";

import {
  postChatMessage,
  type ChatPostState,
  type RegistrationState,
} from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { refuseUnsent, unsentCopy } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";

import { ANSWER_MS } from "./answer-wait";

const idle: RegistrationState = { status: "idle" };

// This press is a message of its own, so no answer is said as it is.
async function post(
  state: ChatPostState,
  data: FormData,
): Promise<RegistrationState> {
  const answer = await postChatMessage(state, data);
  return answer.status === "unanswered"
    ? { status: "error", message: unsentCopy() }
    : answer;
}

/**
 * What stands under a message of the reader's the bot has not answered.
 * A bot known to be working or starting is waited for, for five minutes;
 * after that, or where it is not, it is said that there is no answer yet,
 * and why where the server told; where no answer is coming, that none
 * came. The message can then be sent again, as one that answers this one
 * so this one's mark goes. Of the messages still waited for only the
 * newest offers that, since the others may be queued behind it.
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
  /** Whether a later message is still waited for too. */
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
  const [state, send, pending] = useActionState(refuseUnsent(post), idle);

  if (working && !late && !lost) {
    if (quiet) return null;
    return (
      <li>
        <div role="status" className="flex items-center gap-2.5">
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
      // Only the newest still waited for is announced.
      role={lost || quiet ? undefined : "status"}
      className="-mt-3 flex flex-col items-end gap-1 text-right text-xs text-muted-foreground"
    >
      <p>
        {t(lost ? "chat.noneCame" : "chat.noAnswer")} {reason}
      </p>
      <div className="flex flex-wrap justify-end gap-1">
        {settingsHref && (
          <Button asChild variant="ghost" size="sm" className="max-md:h-11">
            <Link href={settingsHref}>{t("chat.botSettings")}</Link>
          </Button>
        )}
        {mayPost && (lost || !quiet) && (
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
