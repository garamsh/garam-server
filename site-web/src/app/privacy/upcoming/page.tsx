import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PRIVACY_EFFECTIVE_DATE } from "../../_components/legal-dates";
import { inEffect } from "../../_components/legal-edition";
import { NewPrivacy } from "../_components/new-en";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/upcoming",
  locale: "en",
  title: "Privacy (upcoming) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The new text before it takes effect; afterwards it is at the page's own address. */
export default function PrivacyUpcomingPage() {
  if (inEffect(PRIVACY_EFFECTIVE_DATE)) redirect("/privacy");
  return <NewPrivacy at="/upcoming" />;
}
