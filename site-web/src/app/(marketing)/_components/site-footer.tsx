import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

import { SECTIONS } from "./sections";

const PRODUCT_LINKS = [
  { href: "/console", label: "Open the console" },
  { href: "/download", label: "Download" },
  { href: "/login", label: "Sign in" },
  { href: "/abuse", label: "Report abuse" },
];

const FOOTER_LINK =
  "text-sm text-muted-foreground transition-colors hover:text-foreground";

/** Closes the landing page: the brand, the way in, and the anchors again. */
export function SiteFooter() {
  return (
    <footer className="border-t border-border/60">
      <div className="mx-auto grid w-full max-w-shell gap-10 px-6 py-14 md:grid-cols-[2fr_1fr_1fr]">
        <div className="flex flex-col items-start gap-3">
          <BrandMark linkComponent={Link} />
          <p className="max-w-xs text-sm text-pretty text-muted-foreground">
            Identity, organization, and authorization for shared work.
          </p>
        </div>
        <FooterColumn title="Product" links={PRODUCT_LINKS} />
        <FooterColumn
          title="On this page"
          links={SECTIONS.map((section) => ({
            href: `#${section.id}`,
            label: section.label,
          }))}
        />
      </div>
      <div className="border-t border-border/60">
        <div className="mx-auto flex w-full max-w-shell flex-wrap items-center justify-between gap-2 px-6 py-6 text-xs text-muted-foreground">
          <span>garam</span>
          <span className="font-mono">
            grn:&lt;org&gt;/&lt;service&gt;/&lt;type&gt;/&lt;id&gt;
          </span>
        </div>
      </div>
    </footer>
  );
}

function FooterColumn({
  title,
  links,
}: {
  title: string;
  links: { href: string; label: string }[];
}) {
  return (
    <div className="flex flex-col gap-3">
      <h2 className="text-xs font-semibold text-muted-foreground">{title}</h2>
      <ul className="flex flex-col gap-2.5">
        {links.map((link) => (
          <li key={link.href}>
            {/* The console is another origin (ADR-0131): `/console` here
                is a redirect, which a client-side transition would fetch
                as this app's own page. */}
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
  );
}
