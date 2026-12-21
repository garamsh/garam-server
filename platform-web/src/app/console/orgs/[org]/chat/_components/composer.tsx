"use client";

import { useActionState, useEffect, useRef } from "react";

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
 * kept, and a refusal is said under it with what was written left in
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
  const [state, action, pending] = useActionState(
    postChatMessage,
    initialState,
  );
  useEffect(() => {
    if (state.status === "done") form.current?.reset();
  }, [state]);
  return (
    <form
      ref={form}
      action={action}
      className="flex flex-col gap-2 rounded-xl border bg-background p-3"
    >
      <input type="hidden" name="org" value={org} />
      <input type="hidden" name="to" value={to} />
      <Textarea
        name="body"
        required
        maxLength={32768}
        rows={2}
        aria-label={placeholder}
        placeholder={placeholder}
        className="border-0 shadow-none focus-visible:ring-0"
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
            form.current?.requestSubmit();
          }
        }}
      />
      <div className="flex items-center gap-3">
        <Button type="submit" size="sm" disabled={!hydrated || pending}>
          {pending ? t("chat.sending") : t("chat.send")}
        </Button>
        {state.status === "error" && (
          <p role="alert" className="text-sm text-destructive">
            {state.message}
          </p>
        )}
      </div>
    </form>
  );
}
