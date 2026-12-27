import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../_components/legal-edition";
import { NewTerms } from "./_components/new-en";
import { OldTerms } from "./_components/old-en";

export const metadata: Metadata = pageMetadata({
  path: "/terms",
  locale: "en",
  title: "Terms — garam",
  description: "What garam is and how accounts and organizations work.",
  languages: { en: "/terms", ko: "/terms/ko" },
});

export const dynamic = "force-dynamic";

/** Which text is served depends on the day of the request. */
export default function TermsPage() {
  return inEffect() ? <NewTerms at="" /> : <OldTerms at="" />;
}
