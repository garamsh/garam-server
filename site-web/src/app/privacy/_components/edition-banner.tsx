import Link from "next/link";

import { standingOf, upcomingEditions } from "./editions";

const TEXT = {
  en: {
    base: "/privacy",
    takesEffect: (day: string) => `Takes effect: ${day}. `,
    current: "See the current version",
    coming: (day: string) => `A new version takes effect on ${day}. `,
    see: "See the new version",
    previous: "This is the previous version. ",
    past: "This is a past version. ",
    effective: (day: string) => `Effective: ${day}`,
  },
  ko: {
    base: "/privacy/ko",
    takesEffect: (day: string) => `시행 예정: ${day}. `,
    current: "지금의 판 보기",
    coming: (day: string) => `새 판이 ${day}부터 시행됩니다. `,
    see: "새 판 보기",
    previous: "이전 판입니다. ",
    past: "지난 판입니다. ",
    effective: (day: string) => `시행일: ${day}`,
  },
};

/** What a privacy page says of itself above its text, by the day. */
export function EditionBanner({
  lang,
  day,
}: {
  lang: "en" | "ko";
  day: string;
}) {
  const t = TEXT[lang];
  const standing = standingOf(day);
  const current = (
    <Link className="underline" href={t.base}>
      {t.current}
    </Link>
  );
  if (standing === "upcoming") {
    return (
      <p>
        {t.takesEffect(day)}
        {current}
      </p>
    );
  }
  return (
    <>
      {standing === "current" ? (
        upcomingEditions().map((next) => (
          <p key={next}>
            {t.coming(next)}
            <Link className="underline" href={`${t.base}/${next}`}>
              {t.see}
            </Link>
          </p>
        ))
      ) : (
        <p>
          {standing === "previous" ? t.previous : t.past}
          {current}
        </p>
      )}
      <p>{t.effective(day)}</p>
    </>
  );
}
