import type { Metadata } from "next";
import { redirect } from "next/navigation";

import { pageMetadata } from "@/lib/page-metadata";

import { PrivacyEdition } from "../../_components/edition-page";
import { upcomingEditions } from "../../_components/editions";

export const metadata: Metadata = pageMetadata({
  path: "/privacy/ko/upcoming",
  locale: "ko",
  title: "개인정보 처리방침 (시행 예정) — garam",
  description: "garam이 무엇을 왜 두고 어떻게 지우는지 적습니다.",
});

export const dynamic = "force-dynamic";

/** The next text to take effect, while there is one. */
export default function PrivacyKoUpcomingPage() {
  const [next] = upcomingEditions();
  if (!next) redirect("/privacy/ko");
  return <PrivacyEdition day={next} lang="ko" at="/upcoming" />;
}
