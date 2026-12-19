import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";
import { Button } from "@garam/design/ui/button";

import { SECTIONS } from "./sections";

/** The landing page's sticky bar: the section anchors and the way in. */
export function SiteHeader() {
  return (
    <header className="sticky top-0 z-10 border-b border-border/60 bg-background/80 backdrop-blur">
      <div className="mx-auto flex w-full max-w-shell items-center gap-6 px-6 py-3.5">
        <BrandMark linkComponent={Link} />
        <nav
          aria-label="Sections"
          className="hidden items-center gap-6 md:flex"
        >
          {SECTIONS.map((section) => (
            <Link
              key={section.id}
              href={`#${section.id}`}
              className="text-sm text-muted-foreground transition-colors hover:text-foreground"
            >
              {section.label}
            </Link>
          ))}
        </nav>
        <div className="ml-auto flex items-center gap-1.5">
          {/* On a phone the footer carries Download: the header's three
              actions do not fit 390px beside the brand. */}
          <Button asChild variant="ghost" size="sm" className="max-sm:hidden">
            <Link href="/download">Download</Link>
          </Button>
          <Button asChild variant="ghost" size="sm">
            <Link href="/login">Sign in</Link>
          </Button>
          {/* A document navigation: `/console` is the console's origin
              (ADR-0131), which this app redirects to. */}
          <Button asChild size="sm">
            <a href="/console">Open the console</a>
          </Button>
        </div>
      </div>
    </header>
  );
}
