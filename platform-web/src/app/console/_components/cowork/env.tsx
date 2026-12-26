"use client";

import type {
  CommentEnv,
  CoworkEnv,
  SignedIn,
} from "@garam/design/cowork/env/env.tsx";
import type { Word } from "@garam/design/cowork/env/words.ts";
import type { CoworkPort } from "@garam/design/cowork/port/port.ts";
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
  page?: Pick<CoworkEnv, "titleOf"> & Pick<CoworkPort, "findPages">,
  // The marks offered over chosen words, and the tasks and comments
  // where the server serves them, with who is signed in. `mentions`
  // offers the people after @ where there is no page to offer # from.
  extra?: Pick<CoworkEnv, "marks" | "tasks" | "files"> & {
    comments?: CommentEnv;
    signedIn?: SignedIn;
    mentions?: boolean;
    // False where `people` is not the organization's members.
    everyMember?: boolean;
  },
): CoworkEnv {
  const translate = useTranslator();
  const lang = useLocale();
  return useMemo(() => {
    // A member with no nickname is said as that, never as their GRN.
    const called = ({ id, name, bot, look }: CoworkPerson) => ({
      id,
      name: name || translate("people.noName"),
      bot,
      look,
    });
    const offered = people.filter((p) => !p.unlisted);
    // The members were read where the person is among them.
    const everyMember = extra?.everyMember ?? people.some((p) => p.you);
    const findPeople = async (query: string) =>
      offered
        .map(called)
        .filter((p) =>
          p.name.toLowerCase().includes(query.trim().toLowerCase()),
        )
        .slice(0, 8);
    return {
      t: (word: Word, vars?: Record<string, string | number>) =>
        translate(`cowork.w.${word}`, vars),
      lang,
      viewer: people.find((p) => p.you)?.id ?? "",
      people: offered.map(called),
      others: people.filter((p) => p.unlisted).map(called),
      everyMember,
      // With the members read, the bots were too.
      ...(everyMember && { formerBot: translate("people.removedBot") }),
      teams,
      ...(page
        ? {
            titleOf: page.titleOf,
            find: { findPages: page.findPages, findPeople },
          }
        : extra?.mentions && { find: { findPeople } }),
      // A page's body is markdown, which keeps no canvas, and a file only
      // where there are files to send.
      omit: extra?.files ? ["canvas"] : ["canvas", "file"],
      ...(extra?.files && { files: extra.files }),
      ...(extra?.marks && { marks: extra.marks }),
      tasks: extra?.tasks,
      comments: extra?.comments,
      signedIn: extra?.signedIn,
    };
  }, [translate, lang, people, teams, page, extra]);
}

export function useFormatWords() {
  const translate = useTranslator();
  return useMemo(
    () => (word: FormatWord) => translate(`cowork.w.${word}`),
    [translate],
  );
}
