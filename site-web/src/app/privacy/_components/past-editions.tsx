import Link from "next/link";

import { PRIVACY_EDITIONS } from "../../_components/legal-dates";
import { inEffect } from "../../_components/legal-edition";

/** A link to each privacy page before the one in use, the newest first. */
export function PastEditions({ lang }: { lang: "en" | "ko" }) {
  const [prior, next] = PRIVACY_EDITIONS.slice(-2);
  const inUse = inEffect(next!) ? next! : prior!;
  const base = lang === "ko" ? "/privacy/ko" : "/privacy";
  return PRIVACY_EDITIONS.filter((day) => day < inUse)
    .reverse()
    .map((day) => (
      <li key={day}>
        <Link
          className="underline"
          href={`${base}/${day === prior ? "previous" : day}`}
        >
          {lang === "ko" ? `${day} 시행 판` : `The version of ${day}`}
        </Link>
      </li>
    ));
}
