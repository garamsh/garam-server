import { readLocale } from "@/lib/locale-server";

import { LegalLinks } from "../../_components/legal-links";

/** The sign-in card with the legal links under it. */
export default async function LoginLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  const locale = await readLocale();
  return (
    <>
      {children}
      <LegalLinks
        locale={locale}
        className="text-sm text-muted-foreground transition-colors hover:text-foreground pointer-coarse:min-h-11 pointer-coarse:inline-flex pointer-coarse:items-center"
      />
    </>
  );
}
