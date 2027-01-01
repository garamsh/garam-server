import Link from "next/link";

import { standingOf, type Standing } from "./editions";
import { PastEditions } from "./past-editions";

const TEXT: Record<
  "en" | "ko",
  { base: string; until: string; current: string } & Record<Standing, string>
> = {
  en: {
    base: "/privacy",
    upcoming: "the version to come.",
    current: "the current version.",
    previous: "the previous version.",
    past: "a past version.",
    until: "Until then: ",
  },
  ko: {
    base: "/privacy/ko",
    upcoming: "시행 예정인 판.",
    current: "지금의 판.",
    previous: "이전 판.",
    past: "지난 판.",
    until: "지금은: ",
  },
};

const SEE_CURRENT = { en: "see the current version", ko: "지금의 판 보기" };

/** The points of a privacy page's history, by the day of the request. */
export function EditionHistory({
  lang,
  day,
}: {
  lang: "en" | "ko";
  day: string;
}) {
  const t = TEXT[lang];
  const standing = standingOf(day);
  return (
    <>
      <li>
        {day}: {t[standing]}
      </li>
      {standing === "upcoming" ? (
        <li>
          {t.until}
          <Link className="underline" href={t.base}>
            {SEE_CURRENT[lang]}
          </Link>
        </li>
      ) : (
        <PastEditions lang={lang} />
      )}
    </>
  );
}
