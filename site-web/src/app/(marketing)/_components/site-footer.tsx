import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

const PRODUCT_LINKS = [
  { href: "/console", label: "Open the console" },
  { href: "/download", label: "Download" },
  { href: "/login", label: "Sign in" },
  { href: "/abuse", label: "Report abuse" },
];

const FOOTER_LINK =
  "inline-flex items-center text-sm text-muted-foreground transition-colors hover:text-foreground pointer-coarse:min-h-10";

/** Closes the public pages: the brand and the way in again. */
export function SiteFooter() {
  return (
    <footer className="border-t border-border/60">
      <div className="mx-auto grid w-full max-w-shell gap-10 px-6 py-14 md:grid-cols-[2fr_1fr]">
        <div className="flex flex-col items-start gap-3">
          <BrandMark linkComponent={Link} />
          <p className="max-w-xs text-sm text-pretty text-muted-foreground">
            Identity, organization, and authorization for shared work.
          </p>
        </div>
        <div className="flex flex-col gap-3">
          <h2 className="text-xs font-semibold text-muted-foreground">
            Product
          </h2>
          <ul className="flex flex-col gap-2.5 pointer-coarse:gap-0">
            {PRODUCT_LINKS.map((link) => (
              <li key={link.href}>
                {/* The console is another origin (ADR-0131): `/console`
                    here is a redirect, which a client-side transition
                    would fetch as this app's own page. */}
                {link.href === "/console" ? (
                  <a href={link.href} className={FOOTER_LINK}>
                    {link.label}
                  </a>
                ) : (
                  <Link href={link.href} className={FOOTER_LINK}>
                    {link.label}
                  </Link>
                )}
              </li>
            ))}
          </ul>
        </div>
      </div>
    </footer>
  );
}
