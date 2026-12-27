"use client";

import { useId, useOptimistic, useState, useTransition } from "react";

import { setChatSettings } from "@/features/orgs/actions";
import { useTranslator } from "@/lib/messages/locale-context";
import { orRefusal } from "@/lib/unsent-action";

/**
 * Whether the bot's answers to the caller come with what they might say
 * next, their own setting of this chat and on until turned off
 * (ADR-0423).
 */
export function SuggestionSetting({
  org,
  grn,
  on,
}: {
  org: string;
  /** The chat's bot. */
  grn: string;
  on: boolean;
}) {
  const t = useTranslator();
  const hint = useId();
  const [, startTransition] = useTransition();
  const [shown, show] = useOptimistic(on);
  const [failure, setFailure] = useState<string>();
  const choose = (next: boolean) =>
    startTransition(async () => {
      show(next);
      setFailure(undefined);
      const answer = await orRefusal(
        setChatSettings({ org, with: grn }, { suggest: next }),
      );
      if (answer.status === "error") setFailure(answer.message);
    });
  return (
    <div className="flex flex-col gap-1 border-t px-5 py-3">
      <label className="flex items-center gap-2 text-sm">
        <input
          type="checkbox"
          checked={shown}
          aria-describedby={hint}
          onChange={(event) => choose(event.target.checked)}
        />
        {t("chatPanel.suggestions")}
      </label>
      <p id={hint} className="text-xs text-muted-foreground">
        {t("chatPanel.suggestionsHint")}
      </p>
      {failure && (
        <p role="alert" className="text-xs text-danger">
          {failure}
        </p>
      )}
    </div>
  );
}
