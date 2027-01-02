import type { Metadata } from "next";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../_components/edition-page";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/2026-12-21",
  locale: "en",
  title: "Privacy (2026-12-21) — garam",
  description: "What garam keeps about you, why, and how it is deleted.",
});

export const dynamic = "force-dynamic";

/** The text of 2026-12-21, at an address that stays. */
export default function Privacy20261221Page() {
  return <PrivacyEdition day="2026-12-21" lang="en" at="/2026-12-21" />;
}
