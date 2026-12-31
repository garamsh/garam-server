import type { MetadataRoute } from "next";

import { env } from "@/env";
import {
  LANGUAGE_PAGES,
  languageAddress,
  languagesOf,
  LOCALES,
} from "@/lib/locale";

import {
  EFFECTIVE_DATE,
  PRIVACY_EFFECTIVE_DATE,
} from "./_components/legal-dates";
import { inEffect } from "./_components/legal-edition";

// Read when a request arrives: the image is built without the address,
// and which version of a legal page redirects depends on the day.
export const dynamic = "force-dynamic";

/**
 * The pages a visitor reads signed out, which is every page the build
 * found (next.config.ts), and each language page's address per language;
 * a page with one address per language names them all.
 * `/upcoming` redirects once a legal page's new text is in effect and
 * `/previous` until then, so one of the two is left out.
 */
export default function sitemap(): MetadataRoute.Sitemap {
  const redirected = (page: string) => {
    const day = page.startsWith("/privacy")
      ? PRIVACY_EFFECTIVE_DATE
      : EFFECTIVE_DATE;
    return inEffect(day) ? "/upcoming" : "/previous";
  };
  const absolute = (path: string) => new URL(path, env.GARAM_SITE_URL).href;
  return [
    ...(JSON.parse(process.env.PUBLIC_PAGES ?? "[]") as string[]),
    ...LANGUAGE_PAGES.flatMap((page) =>
      LOCALES.map((locale) => languageAddress(page, locale)),
    ),
  ]
    .filter((page) => !page.endsWith(redirected(page)))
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
