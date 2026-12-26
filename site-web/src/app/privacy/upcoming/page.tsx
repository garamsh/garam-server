import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { inEffect } from "../../_components/legal-edition";
import { NewPrivacy } from "../_components/new-en";

export const metadata: Metadata = {
  title: "Privacy (upcoming) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
  alternates: { languages: { ko: "/privacy/ko/upcoming" } },
};

export const dynamic = "force-dynamic";

/** The new text before it takes effect; afterwards it is at the page's own address. */
export default function PrivacyUpcomingPage() {
  if (inEffect()) redirect("/privacy");
  return <NewPrivacy at="/upcoming" />;
}
