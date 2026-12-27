import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../../_components/legal-edition";
import { NewTerms } from "../_components/new-en";

export const metadata: Metadata = pageMetadata({
  path: "/terms/upcoming",
  locale: "en",
  title: "Terms (upcoming) — garam",
  description: "What garam is and how accounts and organizations work.",
  languages: { en: "/terms/upcoming", ko: "/terms/ko/upcoming" },
});

export const dynamic = "force-dynamic";

/** The new text before it takes effect; afterwards it is at the page's own address. */
export default function TermsUpcomingPage() {
  if (inEffect()) redirect("/terms");
  return <NewTerms at="/upcoming" />;
}
