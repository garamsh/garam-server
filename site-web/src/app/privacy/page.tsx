import type { Metadata } from "next";

import { inEffect } from "../_components/legal-edition";
import { NewPrivacy } from "./_components/new-en";
import { OldPrivacy } from "./_components/old-en";

export const metadata: Metadata = {
  title: "Privacy — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
  alternates: { languages: { ko: "/privacy/ko" } },
};

export const dynamic = "force-dynamic";

/** Which text is served depends on the day of the request. */
export default function PrivacyPage() {
  return inEffect() ? <NewPrivacy at="" /> : <OldPrivacy at="" />;
}
