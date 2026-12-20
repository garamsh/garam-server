import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

import { LegalLinks } from "../_components/legal-links";

/**
 * The sign-in shell: the brand panel, on the console sidebar's dimmed
 * surface, states what the product is, and the right column carries
 * the form, with the privacy page and the terms under it. Below `lg`
 * only the form and those links remain.
 */
export default function AuthLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <div className="flex flex-1 lg:grid lg:grid-cols-12">
      <aside className="hidden flex-col gap-12 bg-sidebar p-12 text-sidebar-foreground lg:col-span-5 lg:flex">
        <BrandMark
          linkComponent={Link}
          className="text-xl text-sidebar-accent-foreground"
        />
        <p className="my-auto max-w-sm text-2xl font-semibold tracking-tight text-balance text-sidebar-accent-foreground">
          Make bots on your PC and work together with them.
        </p>
      </aside>
      <main className="flex flex-1 flex-col items-center justify-center gap-8 px-4 py-10 sm:p-6 lg:col-span-7">
        <BrandMark linkComponent={Link} className="text-xl lg:hidden" />
        {children}
        <LegalLinks className="text-sm text-muted-foreground transition-colors hover:text-foreground" />
      </main>
    </div>
  );
}
