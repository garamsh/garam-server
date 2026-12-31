import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PRIVACY_EFFECTIVE_DATE } from "../../../_components/legal-dates";
import { inEffect } from "../../../_components/legal-edition";
import { OldPrivacyKo } from "../../_components/old-ko";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/previous",
  locale: "ko",
  title: "개인정보 처리방침 (이전 판) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** The old text once the new one is in effect; before that it is at the page's own address. */
export default function PrivacyKoPreviousPage() {
  if (!inEffect(PRIVACY_EFFECTIVE_DATE)) redirect("/privacy/ko");
  return <OldPrivacyKo at="/previous" />;
}
