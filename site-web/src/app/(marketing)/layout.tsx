import { readLocale } from "@/lib/locale-server";

import { SiteFooter } from "./_components/site-footer";
import { SiteHeader } from "./_components/site-header";

/** The public shell, in the visitor's language (ADR-0361); no session
 *  is read. */
export default async function MarketingLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const locale = await readLocale();
  return (
    <>
      <SiteHeader locale={locale} />
      <main className="flex-1">{children}</main>
      <SiteFooter locale={locale} />
    </>
  );
}
