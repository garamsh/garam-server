import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { inEffect } from "../../_components/legal-edition";
import { OldTerms } from "../_components/old-en";

export const metadata: Metadata = {
  title: "Terms (previous version) — garam",
  description: "What garam is and how accounts and organizations work.",
  alternates: { languages: { ko: "/terms/ko/previous" } },
};

export const dynamic = "force-dynamic";

/** The old text once the new one is in effect; before that it is at the page's own address. */
export default function TermsPreviousPage() {
  if (!inEffect()) redirect("/terms");
  return <OldTerms at="/previous" />;
}
