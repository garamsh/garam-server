import type { Metadata } from "next";
import { Geist_Mono } from "next/font/google";
// Pretendard is the one UI face. Its dynamic-subset build binds each
// of its files to a unicode-range, which next/font/local cannot
// express, so the package's own stylesheet is imported and the bundler
// self-hosts the files it names: a page loads only the subsets its
// text needs.
import "pretendard/dist/web/variable/pretendardvariable-dynamic-subset.css";

import { isConsoleScreen } from "@/lib/locale";
import { readLocale, readLocales } from "@/lib/locale-server";
import { MenuWidthProvider } from "@/lib/menu-width";
import { readMenuWidth } from "@/lib/menu-width-server";
import { translator } from "@/lib/messages";
import { PathLocaleProvider } from "@/lib/messages/locale-context";
import { THEME_SCRIPT } from "@garam/design/lib/theme";
import { TitleHints } from "@garam/design/ui/title-hints";
import { NewVersion } from "@/components/new-version";
import { ThemeKeeper } from "@/components/theme-keeper";
import "@garam/design/styles/globals.css";
import "./overlays.css";
import "@/styles/primary.css";
import "@/styles/console.css";

// `--font-geist-mono` is the variable the theme block in globals.css
// reads for `font-mono`.
const geistMono = Geist_Mono({
  variable: "--font-geist-mono",
  subsets: ["latin"],
});

/** Head metadata for every route that does not set its own. */
export async function generateMetadata(): Promise<Metadata> {
  return {
    title: "garam",
    description: translator(await readLocale())("shared.appDescription"),
  };
}

/**
 * The document itself: the root layout owns `<html>` and `<body>`. The
 * theme script sets a class on `<html>` before React hydrates it, which
 * is the one attribute difference `suppressHydrationWarning` admits.
 */
export default async function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  const [locales, menuWidth] = await Promise.all([
    readLocales(),
    readMenuWidth(),
  ]);
  const locale = isConsoleScreen(locales.path) ? locales.console : locales.app;
  return (
    <html
      lang={locale}
      className={`${geistMono.variable} h-full antialiased`}
      suppressHydrationWarning
    >
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_SCRIPT }} />
      </head>
      <body className="flex min-h-full flex-col">
        <ThemeKeeper />
        <TitleHints />
        <PathLocaleProvider app={locales.app} console={locales.console}>
          <MenuWidthProvider width={menuWidth}>{children}</MenuWidthProvider>
          <NewVersion />
        </PathLocaleProvider>
      </body>
    </html>
  );
}
