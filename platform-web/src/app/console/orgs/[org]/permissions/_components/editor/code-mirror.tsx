"use client";

import { defaultKeymap, history, historyKeymap } from "@codemirror/commands";
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import {
  Compartment,
  EditorState,
  StateEffect,
  StateField,
} from "@codemirror/state";
import {
  Decoration,
  EditorView,
  keymap,
  lineNumbers,
  type DecorationSet,
} from "@codemirror/view";
import { tags } from "@lezer/highlight";
import { useEffect, useRef, useState } from "react";

import { cedarLanguage } from "./cedar-language";

// The tone colours are drawn for glyphs, too light for small text on a
// light surface, so the code mixes each with the text colour.
const highlight = HighlightStyle.define([
  {
    tag: tags.keyword,
    class:
      "text-[color-mix(in_oklab,color-mix(in_oklch,var(--info)_60%,var(--danger))_85%,var(--foreground))]",
  },
  {
    tag: tags.typeName,
    class: "text-[color-mix(in_oklab,var(--info)_70%,var(--foreground))]",
  },
  {
    tag: tags.string,
    class: "text-[color-mix(in_oklab,var(--ok)_70%,var(--foreground))]",
  },
  { tag: tags.comment, class: "text-muted-foreground" },
]);

const markLines = StateEffect.define<readonly number[]>();

// The lines a check found fault with. They move with the text until the
// next check answers.
const marked = StateField.define<DecorationSet>({
  create: () => Decoration.none,
  update(marks, transaction) {
    let next = marks.map(transaction.changes);
    for (const effect of transaction.effects) {
      if (!effect.is(markLines)) continue;
      const { doc } = transaction.state;
      const lines = [...new Set(effect.value)]
        .filter((line) => line >= 1 && line <= doc.lines)
        .sort((a, b) => a - b);
      next = Decoration.set(
        lines.map((line) =>
          Decoration.line({
            class: "bg-destructive/15",
            attributes: { "data-fault": "" },
          }).range(doc.line(line).from),
        ),
      );
    }
    return next;
  },
  provide: (field) => EditorView.decorations.from(field),
});

// Sizes are in rem so that a line stays as tall as its text when the
// reader enlarges it.
const look = EditorView.theme({
  "&": { fontSize: "0.875rem" },
  "&.cm-focused": { outline: "2px solid var(--ring)" },
  ".cm-content": { fontFamily: "var(--font-mono)", padding: "14px 0" },
  ".cm-line": { padding: "0 20px", lineHeight: "1.5rem" },
  ".cm-gutters": {
    backgroundColor: "transparent",
    color: "var(--muted-foreground)",
    border: "none",
    lineHeight: "1.5rem",
  },
  ".cm-lineNumbers .cm-gutterElement": { minWidth: "44px", padding: "0" },
  ".cm-cursor": { borderLeftColor: "var(--foreground)" },
});

/**
 * The text of a policy, edited. Tab is left to the page, so the
 * keyboard leaves the editor as it leaves any field.
 */
export default function CodeMirror({
  value,
  onChange,
  faultLines,
  invalid,
  describedBy,
  label,
  readOnly = false,
}: {
  value: string;
  onChange?: (text: string) => void;
  faultLines: readonly number[];
  /** Whether the service refused the text. */
  invalid: boolean;
  /** The element saying what is wrong with it. */
  describedBy?: string;
  label: string;
  /** The text is shown and takes no edit. */
  readOnly?: boolean;
}) {
  const host = useRef<HTMLDivElement>(null);
  const view = useRef<EditorView>(null);
  const change = useRef(onChange);
  const starting = useRef(value);
  const [refused] = useState(() => new Compartment());
  useEffect(() => {
    change.current = onChange;
  }, [onChange]);

  useEffect(() => {
    const made = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: starting.current,
        extensions: [
          lineNumbers(),
          history(),
          keymap.of([...defaultKeymap, ...historyKeymap]),
          cedarLanguage,
          syntaxHighlighting(highlight),
          marked,
          look,
          refused.of([]),
          EditorState.readOnly.of(readOnly),
          EditorView.lineWrapping,
          EditorView.contentAttributes.of({
            "aria-label": label,
            "aria-multiline": "true",
            spellcheck: "false",
            ...(readOnly && { "aria-readonly": "true" }),
          }),
          EditorView.updateListener.of((update) => {
            if (update.docChanged)
              change.current?.(update.state.doc.toString());
          }),
        ],
      }),
    });
    view.current = made;
    return () => made.destroy();
  }, [label, readOnly, refused]);

  // Text the service wrote replaces what is typed.
  useEffect(() => {
    const made = view.current;
    if (!made || made.state.doc.toString() === value) return;
    made.dispatch({
      changes: { from: 0, to: made.state.doc.length, insert: value },
    });
  }, [value]);

  useEffect(() => {
    view.current?.dispatch({ effects: markLines.of(faultLines) });
  }, [faultLines]);

  useEffect(() => {
    view.current?.dispatch({
      effects: refused.reconfigure(
        EditorView.contentAttributes.of({
          ...(invalid && { "aria-invalid": "true" }),
          ...(describedBy && { "aria-describedby": describedBy }),
        }),
      ),
    });
  }, [invalid, describedBy, refused]);

  return <div ref={host} />;
}
