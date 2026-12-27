import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../../../_components/legal-edition";
import { OldTermsKo } from "../../_components/old-ko";

export const metadata: Metadata = pageMetadata({
  path: "/terms/ko/previous",
  locale: "ko",
  title: "서비스 약관 (이전 판) — garam",
  description: "garam이 무엇인지, 계정과 조직이 어떻게 움직이는지 적습니다.",
  languages: { en: "/terms/previous", ko: "/terms/ko/previous" },
});

export const dynamic = "force-dynamic";

/** The old text once the new one is in effect; before that it is at the page's own address. */
export default function TermsKoPreviousPage() {
  if (!inEffect()) redirect("/terms/ko");
  return <OldTermsKo at="/previous" />;
}
