import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../../../_components/legal-edition";
import { OldPrivacyKo } from "../../_components/old-ko";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/previous",
  locale: "ko",
  title: "개인정보 처리방침 (이전 판) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
  languages: { en: "/privacy/previous", ko: "/privacy/ko/previous" },
});

export const dynamic = "force-dynamic";

/** The old text once the new one is in effect; before that it is at the page's own address. */
export default function PrivacyKoPreviousPage() {
  if (!inEffect()) redirect("/privacy/ko");
  return <OldPrivacyKo at="/previous" />;
}
