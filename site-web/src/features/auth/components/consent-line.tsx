import Link from "next/link";

import type { Locale } from "@/lib/locale";

/**
 * What the line says around its two links. The privacy policy is
 * something to read and is never agreed to.
 */
const WORDS = {
  en: {
    before: "By creating an account, you agree to the ",
    terms: { href: "/terms", label: "Terms of Service" },
    between: ". Please also see the ",
    privacy: { href: "/privacy", label: "Privacy Policy" },
    after: ".",
  },
  ko: {
    before: "계정을 만들면 ",
    terms: { href: "/terms/ko", label: "이용약관" },
    between: "에 동의하게 됩니다. ",
    privacy: { href: "/privacy/ko", label: "개인정보 처리방침" },
    after: "도 확인해 주세요.",
  },
} satisfies Record<Locale, unknown>;

/** What making an account agrees to, with the two pages it names. */
export function ConsentLine({ locale }: { locale: Locale }) {
  const words = WORDS[locale];
  const link = "text-foreground underline underline-offset-4";
  return (
    <p className="text-center text-sm text-pretty text-muted-foreground break-keep">
      {words.before}
      <Link href={words.terms.href} className={link}>
        {words.terms.label}
      </Link>
      {words.between}
      <Link href={words.privacy.href} className={link}>
        {words.privacy.label}
      </Link>
      {words.after}
    </p>
  );
}
