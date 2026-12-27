import { readAddressLocale, readLocale } from "@/lib/locale-server";

import { SiteFooter } from "./_components/site-footer";
import { SiteHeader } from "./_components/site-header";

import "./_components/landing/landing.css";

/** The public shell, in the visitor's language (ADR-0361); no session
 *  is read. */
export default async function MarketingLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const [locale, address] = await Promise.all([
    readLocale(),
    readAddressLocale(),
  ]);
  return (
    <>
      <SiteHeader locale={locale} address={address} />
      <main className="flex-1">{children}</main>
      <SiteFooter locale={locale} address={address} />
    </>
  );
}
