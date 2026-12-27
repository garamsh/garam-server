import type { Metadata } from "next";

import { languagesOf, type Locale } from "./locale";
import { PITCH } from "./pitch";

/**
 * The head of one public page: its canonical address and what a shared
 * link shows. `path` is the page's own address, whose other languages
 * `languagesOf` names; the root layout's `metadataBase` puts the site's
 * origin before it. A page's
 * `alternates` and `openGraph` replace a parent's whole, so both are
 * built here rather than inherited.
 */
export function pageMetadata({
  path,
  locale,
  title,
  description,
}: {
  path: string;
  locale: Locale;
  title: string;
  description: string;
}): Metadata {
  const languages = languagesOf(path);
  return {
    title,
    description,
    alternates: { canonical: path, ...(languages && { languages }) },
    openGraph: {
      type: "website",
      siteName: "garam",
      url: path,
      title,
      description,
      locale: locale === "ko" ? "ko_KR" : "en_US",
      images: [
        {
          url: `/og-${locale}.png`,
          width: 1200,
          height: 630,
          alt: PITCH[locale],
        },
      ],
    },
    twitter: { card: "summary_large_image" },
  };
}
