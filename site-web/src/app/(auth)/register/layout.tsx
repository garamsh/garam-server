import Link from "next/link";

import { readLocale } from "@/lib/locale-server";

const PRIVACY = {
  en: { href: "/privacy", label: "Privacy Policy" },
  ko: { href: "/privacy/ko", label: "개인정보 처리방침" },
} as const;

/**
 * The register card with the privacy policy under it, to read: the terms
 * are agreed to on the card, beside their own link.
 */
export default async function RegisterLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const { href, label } = PRIVACY[await readLocale()];
  return (
    <>
      {children}
      <Link
        href={href}
        className="-mt-2 text-sm text-muted-foreground transition-colors hover:text-foreground pointer-coarse:inline-flex pointer-coarse:min-h-11 pointer-coarse:items-center"
      >
        {label}
      </Link>
    </>
  );
}
