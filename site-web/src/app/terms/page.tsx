import type { Metadata } from "next";

import { inEffect } from "../_components/legal-edition";
import { NewTerms } from "./_components/new-en";
import { OldTerms } from "./_components/old-en";

export const metadata: Metadata = {
  title: "Terms — garam",
  description: "What garam is and how accounts and organizations work.",
  alternates: { languages: { ko: "/terms/ko" } },
};

export const dynamic = "force-dynamic";

/** Which text is served depends on the day of the request. */
export default function TermsPage() {
  return inEffect() ? <NewTerms at="" /> : <OldTerms at="" />;
}
