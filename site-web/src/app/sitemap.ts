import type { MetadataRoute } from "next";

import { env } from "@/env";
import {
  LANGUAGE_PAGES,
  languageAddress,
  languagesOf,
  LOCALES,
} from "@/lib/locale";

import { EFFECTIVE_DATE } from "./_components/legal-dates";
import { inEffect } from "./_components/legal-edition";
import {
  previousEdition,
  upcomingEditions,
} from "./privacy/_components/editions";

// Read when a request arrives: the image is built without the address,
// and which version of a legal page redirects depends on the day.
export const dynamic = "force-dynamic";

/**
 * The pages a visitor reads signed out, which is every page the build
 * found (next.config.ts), and each language page's address per language;
 * a page with one address per language names them all. The help page is
 * listed only where it is served. A legal page's `/upcoming` and
 * `/previous` redirect while there is no such version, and are left out
 * then.
 */
export default function sitemap(): MetadataRoute.Sitemap {
  const redirects = (page: string) => {
    const privacy = page.startsWith("/privacy");
    if (page.endsWith("/upcoming")) {
      return privacy
        ? upcomingEditions().length === 0
        : inEffect(EFFECTIVE_DATE);
    }
    if (page.endsWith("/previous")) {
      return privacy
        ? previousEdition() === undefined
        : !inEffect(EFFECTIVE_DATE);
    }
    return false;
  };
  const absolute = (path: string) => new URL(path, env.GARAM_SITE_URL).href;
  return [
    ...(JSON.parse(process.env.PUBLIC_PAGES ?? "[]") as string[]),
    ...LANGUAGE_PAGES.flatMap((page) =>
      LOCALES.map((locale) => languageAddress(page, locale)),
    ),
  ]
    .filter((page) => !redirects(page))
    .filter((page) => env.GARAM_HELP_PAGE || !/^\/help(\/|$)/.test(page))
    .map((page) => {
      const languages = languagesOf(page);
      return {
        url: absolute(page),
        ...(languages && {
          alternates: {
            languages: Object.fromEntries(
              Object.entries(languages).map(([language, path]) => [
                language,
                absolute(path),
              ]),
            ),
          },
        }),
      };
    });
}
