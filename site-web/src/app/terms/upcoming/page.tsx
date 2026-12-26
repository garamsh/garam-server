import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { inEffect } from "../../_components/legal-edition";
import { NewTerms } from "../_components/new-en";

export const metadata: Metadata = {
  title: "Terms (upcoming) — garam",
  description: "What garam is and how accounts and organizations work.",
  alternates: { languages: { ko: "/terms/ko/upcoming" } },
};

export const dynamic = "force-dynamic";

/** The new text before it takes effect; afterwards it is at the page's own address. */
export default function TermsUpcomingPage() {
  if (inEffect()) redirect("/terms");
  return <NewTerms at="/upcoming" />;
}
