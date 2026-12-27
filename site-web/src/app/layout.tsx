import type { Metadata } from "next";
import { Geist_Mono } from "next/font/google";
import localFont from "next/font/local";
// Pretendard is the one UI face. Its dynamic-subset build binds each
// of its files to a unicode-range, which next/font/local cannot
// express, so the package's own stylesheet is imported and the bundler
// self-hosts the files it names: a page loads only the subsets its
// text needs.
import "pretendard/dist/web/variable/pretendardvariable-dynamic-subset.css";

import { THEME_SCRIPT } from "@garam/design/lib/theme";

import { env } from "@/env";
import { readLocale } from "@/lib/locale-server";
import { PITCH } from "@/lib/pitch";
import { NewVersion } from "./_components/new-version";
import "@garam/design/styles/globals.css";
import "@/styles/primary.css";
import "@/styles/fields.css";
import "@/styles/latin.css";

// `--font-geist-mono` is the variable the theme block in globals.css
// reads for `font-mono`.
const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

// Pretendard's Latin subset, the one file every page's text needs,
// through next/font as well: it is preloaded, and the text waits for
// it rather than being set in a fallback first, so the page does not
// reflow when it lands (ADR-0361). Waiting also keeps the browser from
// reaching for the same file's unicode-range face in the package
// stylesheet, which the family before it already covers.
const pretendardLatin = localFont({
  src: "../../node_modules/pretendard/dist/web/variable/woff2-dynamic-subset/PretendardVariable.subset.91.woff2",
  variable: "--font-pretendard-latin",
  weight: "45 920",
  display: "block",
  adjustFontFallback: "Arial",
});

/** Head metadata for every route that does not set its own. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    // What makes a page's canonical address and share picture absolute.
    metadataBase: new URL(env.GARAM_SITE_URL),
    title: "garam",
    description: PITCH[await readLocale()],
  };
}

/**
 * The document itself: the root layout owns `<html>` and `<body>`. The
 * theme script sets a class on `<html>` before React hydrates it, which
 * is the one attribute difference `suppressHydrationWarning` admits.
 * Its language is the one the page is served in (ADR-0361).
 */
export default async function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  const locale = await readLocale();
  return (
    <html
      lang={locale}
      className={`${geistMono.variable} ${pretendardLatin.variable} h-full antialiased`}
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_SCRIPT }} />
      </head>
      <body className="flex min-h-full flex-col">
        {children}
        <NewVersion locale={locale} />
      </body>
    </html>
  );
}
