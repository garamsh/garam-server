import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PRIVACY_EFFECTIVE_DATE } from "../../_components/legal-dates";
import { inEffect } from "../../_components/legal-edition";
import { OldPrivacy } from "../_components/old-en";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/previous",
  locale: "en",
  title: "Privacy (previous version) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The old text once the new one is in effect; before that it is at the page's own address. */
export default function PrivacyPreviousPage() {
  if (!inEffect(PRIVACY_EFFECTIVE_DATE)) redirect("/privacy");
  return <OldPrivacy at="/previous" />;
}
