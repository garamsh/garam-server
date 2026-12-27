import Link from "next/link";

import { languageAddress, type Locale } from "@/lib/locale";

import { LegalLinks } from "../../_components/legal-links";
import { HomeLink } from "./home-link";
import { LanguageSwitch } from "./language-switch";

const FOOTER_LINK =
  "flex min-h-9 w-max max-w-full items-center rounded-md text-[15.5px] text-muted-foreground transition-colors hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring max-[1000px]:min-h-11 pointer-coarse:min-h-11";

const HEADING = "mb-1.5 text-[15px] font-semibold";

const WORDS = {
  en: {
    product: "Product",
    legal: "Legal",
    contact: "Contact",
    download: "Download",
    signIn: "Sign in",
    abuse: "Report abuse",
  },
  ko: {
    product: "제품",
    legal: "약관",
    contact: "문의",
    download: "내려받기",
    signIn: "로그인",
    abuse: "악용 신고",
  },
} as const;

/**
 * Closes the public pages (ADR-0454): the brand and the other language,
 * then the product, the legal pages and how to reach support.
 */
export function SiteFooter({
  locale,
  address,
}: {
  locale: Locale;
  address: Locale | null;
}) {
  const words = WORDS[locale];
  return (
    <footer className="border-t border-border pt-16 pb-12 max-[1000px]:py-12">
      <div className="mx-auto grid w-(--site-wrap) grid-cols-[minmax(0,1.6fr)_repeat(3,minmax(0,1fr))] items-start gap-x-8 gap-y-10 max-[1000px]:grid-cols-2">
        <div className="max-[1000px]:col-span-2">
          <HomeLink address={address} className="min-h-11 text-[1.75rem]" />
          <small className="mt-2.5 block text-sm text-muted-foreground">
            © 2026 가람
          </small>
          <LanguageSwitch locale={locale} className={FOOTER_LINK} />
        </div>
        <nav aria-label={words.product}>
          <h2 className={HEADING}>{words.product}</h2>
          <Link
            href={languageAddress("/download", address)}
            className={FOOTER_LINK}
          >
            {words.download}
          </Link>
          <Link href="/login" className={FOOTER_LINK}>
            {words.signIn}
          </Link>
        </nav>
        <div>
          <h2 className={HEADING}>{words.legal}</h2>
          <LegalLinks
            locale={locale}
            className={FOOTER_LINK}
            abuse={words.abuse}
            full
          />
        </div>
        <nav aria-label={words.contact}>
          <h2 className={HEADING}>{words.contact}</h2>
          <a href="mailto:support@garam.sh" className={FOOTER_LINK}>
            support@garam.sh
          </a>
        </nav>
      </div>
    </footer>
  );
}
