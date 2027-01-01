import type { Translate } from "@/lib/messages";

import type { Person } from "../person-choice";

/** People and teams as garam named them, or said to have no name. */
export const partiesOf = (
  parties: { grn: string; name?: string }[] | undefined,
  t: Translate,
): Person[] =>
  (parties ?? []).map(({ grn, name }) => ({
    grn,
    name: name ?? t("people.noName"),
  }));

/** Who reads the mail while nobody was added. */
export const aloneText = (responsible: string | undefined, t: Translate) =>
  responsible === undefined
    ? t("botMail.noReaders")
    : t("botMail.onlyOne", { name: responsible });
