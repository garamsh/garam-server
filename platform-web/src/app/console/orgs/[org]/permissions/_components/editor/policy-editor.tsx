"use client";

import { useState } from "react";

import { useTranslator } from "@/lib/messages/locale-context";

import { ChoiceCard } from "./choice-card";
import { CodePanel } from "./code-panel";
import type { Choices, CheckOutcome, EditorNames, PolicyDraft } from "./model";
import { useDraft } from "./use-draft";
import { describe } from "./words";

/** What the page around the editor is told of its text. */
type EditorState = {
  savable: boolean;
  /** A list is empty, which a press on save calls out. */
  missing: boolean;
  callOut: () => void;
  text: string;
  sentence?: string;
  /** The choices shown, where the text can be shown as choices. */
  choices?: Choices;
};

/**
 * A permit or a guardrail, written as its text or by the choices above
 * it (ADR-0438). It reads nothing itself: the names and the check are
 * given to it. The text is submitted as `text`; `header` stands above
 * it and `footer` below, each told whether the text may be saved.
 */
export function PolicyEditor({
  kind,
  initialText,
  names,
  check,
  error,
  header,
  footer,
}: {
  kind: "permit" | "guardrail";
  initialText: string;
  names: EditorNames;
  check: (kind: string, draft: PolicyDraft) => Promise<CheckOutcome>;
  /** What a save was refused with. */
  error?: string;
  header?: (state: EditorState) => React.ReactNode;
  footer?: (state: EditorState) => React.ReactNode;
}) {
  const t = useTranslator();
  const draft = useDraft({ initialText, org: names.org.grn, kind, check });
  const { text, report, picking, refused, unchecked, shown } = draft;
  const current = report?.text === text;
  const problems = picking ? refused : (report?.problems ?? []);
  const waiting = picking
    ? picking.emptied.size === 0 && refused.length === 0
    : text.trim() !== "" && !current;

  const sentence =
    shown && shown.emptied.size === 0 && (picking || current)
      ? describe(t, names, kind, shown.choices)
      : undefined;
  const [asked, setAsked] = useState(false);
  const state: EditorState = {
    savable: draft.savable,
    missing: (picking?.emptied.size ?? 0) > 0,
    callOut: () => setAsked(true),
    text,
    sentence,
    choices: shown?.choices,
  };

  return (
    <div className="flex flex-col gap-6">
      <input type="hidden" name="text" value={text} />
      {header?.(state)}
      {shown ? (
        <ChoiceCard
          picking={shown}
          names={names}
          asked={asked}
          onPick={draft.pick}
        />
      ) : (
        <p className="rounded-[10px] border bg-card px-5 py-4 text-muted-foreground">
          {t(
            !current
              ? "permissions.editor.reading"
              : problems.length > 0
                ? "permissions.editor.faultyNoChoices"
                : "permissions.editor.codeOnly",
          )}
        </p>
      )}
      <CodePanel
        text={text}
        onChange={draft.type}
        onFormat={draft.format}
        problems={problems}
        error={error}
        state={
          unchecked
            ? "unchecked"
            : problems.length > 0
              ? "faulty"
              : waiting
                ? "checking"
                : current
                  ? "fine"
                  : "idle"
        }
      />
      {footer?.(state)}
    </div>
  );
}
