import { cookies } from "next/headers";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { siteUrl } from "@/lib/site-url";
import {
  isAhead,
  startsAt,
  TERMS_CLOSED_COOKIE,
  TERMS_EFFECTIVE_DATE,
  TERMS_NOTICE,
} from "@/lib/terms-change";

import { TermsNotice } from "./terms-notice";

/**
 * Tells a signed-in person that the terms and the privacy policy are
 * about to change: from the deployment of a new date until that day
 * begins in Korea, unless this browser closed that notice. The
 * server decides both, so its HTML and the browser's first render
 * agree.
 */
export async function TermsLine({ place }: { place: "menu" | "top" }) {
  const [jar, locale] = await Promise.all([cookies(), readLocale()]);
  const date = TERMS_EFFECTIVE_DATE;
  if (!isAhead(date)) return null;
  if (jar.get(TERMS_CLOSED_COOKIE)?.value === TERMS_NOTICE) return null;

  const t = translator(locale);
  const day = new Intl.DateTimeFormat(locale, {
    month: "long",
    day: "numeric",
    timeZone: "Asia/Seoul",
  }).format(startsAt(date));
  const path = locale === "ko" ? "/ko/upcoming" : "/upcoming";
  return (
    <TermsNotice
      // A new notice stands, closed or not.
      key={TERMS_NOTICE}
      place={place}
      notice={TERMS_NOTICE}
      text={t("shell.terms.change", { date: day })}
      links={[
        { href: siteUrl(`/terms${path}`), label: t("shell.terms.terms") },
        { href: siteUrl(`/privacy${path}`), label: t("shell.terms.privacy") },
      ]}
      close={t("shell.terms.close")}
    />
  );
}
