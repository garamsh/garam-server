import { cookies } from "next/headers";

import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";
import { siteUrl } from "@/lib/site-url";
import {
  isAhead,
  PRIVACY_EFFECTIVE_DATE,
  startsAt,
  TERMS_CLOSED_COOKIE,
  TERMS_EFFECTIVE_DATE,
  TERMS_NOTICE,
} from "@/lib/terms-change";

import { TermsNotice } from "./terms-notice";

/**
 * Tells a signed-in person of each change that was announced and has
 * not taken effect: from the deployment of a new date until that day
 * begins in Korea, unless this browser closed that notice. The
 * server decides both, so its HTML and the browser's first render
 * agree.
 */
export async function TermsLine({ place }: { place: "menu" | "top" }) {
  const [jar, locale] = await Promise.all([cookies(), readLocale()]);
  const terms = isAhead(TERMS_EFFECTIVE_DATE);
  const privacy = isAhead(PRIVACY_EFFECTIVE_DATE);
  if (!terms && !privacy) return null;
  if (jar.get(TERMS_CLOSED_COOKIE)?.value === TERMS_NOTICE) return null;

  const t = translator(locale);
  const dayOf = (date: string) =>
    new Intl.DateTimeFormat(locale, {
      month: "long",
      day: "numeric",
      timeZone: "Asia/Seoul",
    }).format(startsAt(date));
  // Dated addresses: `/upcoming` is the next privacy policy to take
  // effect, and while two are to come that is one of them alone.
  const lang = locale === "ko" ? "/ko" : "";
  const privacyAt = (date: string) => siteUrl(`/privacy${lang}/${date}`);
  const texts: string[] = [];
  const links: { href: string; label: string }[] = [];
  if (terms) {
    texts.push(t("shell.terms.both", { date: dayOf(TERMS_EFFECTIVE_DATE) }));
    links.push(
      {
        href: siteUrl(`/terms${lang}/upcoming`),
        label: t("shell.terms.terms"),
      },
      {
        href: privacyAt(TERMS_EFFECTIVE_DATE),
        label: t("shell.terms.privacyOf", {
          date: dayOf(TERMS_EFFECTIVE_DATE),
        }),
      },
    );
  }
  if (privacy) {
    texts.push(
      t("shell.terms.change", { date: dayOf(PRIVACY_EFFECTIVE_DATE) }),
    );
    links.push({
      href: privacyAt(PRIVACY_EFFECTIVE_DATE),
      label: terms
        ? t("shell.terms.privacyOf", { date: dayOf(PRIVACY_EFFECTIVE_DATE) })
        : t("shell.terms.privacy"),
    });
  }
  return (
    <TermsNotice
      // A new notice stands, closed or not.
      key={TERMS_NOTICE}
      place={place}
      notice={TERMS_NOTICE}
      texts={texts}
      links={links}
      close={t("shell.terms.close")}
    />
  );
}
