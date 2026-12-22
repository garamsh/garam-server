"use client";

import type { CoworkEnv } from "@garam/design/cowork/env/env.tsx";
import type { Word } from "@garam/design/cowork/env/words.ts";
import type { FormatWord } from "@garam/design/cowork/editor/format-bubble.tsx";
import { useMemo } from "react";

import type { CoworkPerson, CoworkTeam } from "@/features/orgs";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";

/**
 * What the shared screens ask of the console: its words, its language,
 * who the person is and whom a page may name. The catalogue holds each
 * word the screens say under `cowork.w.`, which the type of `t` keeps
 * whole.
 */
export function useCoworkEnv(
  people: readonly CoworkPerson[],
  teams: CoworkTeam[],
): CoworkEnv {
  const translate = useTranslator();
  const lang = useLocale();
  return useMemo(
    () => ({
      t: (word: Word, vars?: Record<string, string | number>) =>
        translate(`cowork.w.${word}`, vars),
      lang,
      viewer: people.find((p) => p.you)?.id ?? "",
      people: people.map(({ id, name, bot }) => ({
        id,
        name: name || id,
        bot,
      })),
      teams,
      // A page's body is markdown, which keeps neither.
      omit: ["canvas", "file"],
    }),
    [translate, lang, people, teams],
  );
}

export function useFormatWords() {
  const translate = useTranslator();
  return useMemo(
    () => (word: FormatWord) => translate(`cowork.w.${word}`),
    [translate],
  );
}
