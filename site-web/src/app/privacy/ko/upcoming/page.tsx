import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../../../_components/legal-edition";
import { NewPrivacyKo } from "../../_components/new-ko";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/upcoming",
  locale: "ko",
  title: "개인정보 처리방침 (시행 예정) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
  languages: { en: "/privacy/upcoming", ko: "/privacy/ko/upcoming" },
});

export const dynamic = "force-dynamic";

/** The new text before it takes effect; afterwards it is at the page's own address. */
export default function PrivacyKoUpcomingPage() {
  if (inEffect()) redirect("/privacy/ko");
  return <NewPrivacyKo at="/upcoming" />;
}
