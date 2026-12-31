import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PRIVACY_EFFECTIVE_DATE } from "../_components/legal-dates";
import { inEffect } from "../_components/legal-edition";
import { NewPrivacy } from "./_components/new-en";
import { OldPrivacy } from "./_components/old-en";

export const metadata: Metadata = pageMetadata({
  path: "/privacy",
  locale: "en",
  title: "Privacy — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** Which text is served depends on the day of the request. */
export default function PrivacyPage() {
  return inEffect(PRIVACY_EFFECTIVE_DATE) ? (
    <NewPrivacy at="" />
  ) : (
    <OldPrivacy at="" />
  );
}
