import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

import { readLocale } from "@/lib/locale-server";

import { LegalLinks } from "../_components/legal-links";

/**
 * The sign-in shell: one centred column at every width, the brand over
 * the form and the privacy page and the terms under it. The card's top
 * is held at a fifth of the screen's height, so the form does not move
 * as what the card holds changes.
 */
export default async function AuthLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const locale = await readLocale();
  return (
    <main className="flex flex-1 flex-col items-center gap-8 px-4 pt-[max(2.5rem,calc(20vh-4rem))] pb-10">
      <BrandMark linkComponent={Link} className="text-[1.75rem]" />
      {children}
      <LegalLinks
        locale={locale}
        className="text-sm text-muted-foreground transition-colors hover:text-foreground pointer-coarse:min-h-11 pointer-coarse:inline-flex pointer-coarse:items-center"
      />
    </main>
  );
}
