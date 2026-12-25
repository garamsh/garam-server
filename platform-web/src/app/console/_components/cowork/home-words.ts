import type { HomeWords } from "@garam/design/cowork/home/home.tsx";

import { useTranslator } from "@/lib/messages/locale-context";

/** The words of the shared list of what changed last, but for its empty line. */
export function useHomeWords(empty: string): HomeWords {
  const t = useTranslator();
  return {
    empty,
    find: t("cowork.home.find"),
    untitled: t("cowork.w.untitled"),
    justNow: t("cowork.w.justNow"),
    reading: t("cowork.home.reading"),
    today: t("cowork.home.today"),
    yesterday: t("cowork.home.yesterday"),
    week: t("cowork.home.week"),
    earlier: t("cowork.home.earlier"),
  };
}
