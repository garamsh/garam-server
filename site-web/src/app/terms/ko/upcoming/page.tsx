import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { inEffect } from "../../../_components/legal-edition";
import { NewTermsKo } from "../../_components/new-ko";

export const metadata: Metadata = pageMetadata({
  path: "/terms/ko/upcoming",
  locale: "ko",
  title: "서비스 약관 (시행 예정) — garam",
  description: "garam이 무엇인지, 계정과 조직이 어떻게 움직이는지 적습니다.",
  languages: { en: "/terms/upcoming", ko: "/terms/ko/upcoming" },
});

export const dynamic = "force-dynamic";

/** The new text before it takes effect; afterwards it is at the page's own address. */
export default function TermsKoUpcomingPage() {
  if (inEffect()) redirect("/terms/ko");
  return <NewTermsKo at="/upcoming" />;
}
