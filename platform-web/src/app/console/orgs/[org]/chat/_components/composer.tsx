"use client";

import { ArrowUp } from "lucide-react";
import { useActionState, useRef, useState } from "react";

import {
  postChatMessage,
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
  to,
  placeholder,
}: {
  org: string;
  to: string;
  placeholder: string;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const form = useRef<HTMLFormElement>(null);
  const [draft, setDraft] = useState("");
  const [state, action, pending] = useActionState(
    async (was: RegistrationState, data: FormData) => {
      const answer = await postChatMessage(was, data);
      if (answer.status === "done") {
        // What was typed meanwhile stays.
        setDraft((now) => (now === data.get("body") ? "" : now));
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
      <div className="flex items-end gap-2 rounded-xl border bg-card p-2 focus-within:border-ring">
        <Textarea
          name="body"
          required
          maxLength={32768}
          rows={1}
          value={draft}
          onChange={(event) => setDraft(event.target.value)}
          aria-label={placeholder}
          placeholder={placeholder}
          className="max-h-50 min-h-14 resize-none border-0 bg-transparent px-2 py-1.5 shadow-none focus-visible:ring-0 dark:bg-transparent"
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
          className="max-md:size-11"
        >
          <ArrowUp aria-hidden />
        </Button>
      </div>
    </form>
  );
}
