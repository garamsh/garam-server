import type { Metadata } from "next";

import { inEffect } from "../../_components/legal-edition";
import { NewTermsKo } from "../_components/new-ko";
import { OldTermsKo } from "../_components/old-ko";

export const metadata: Metadata = {
  title: "서비스 약관 — garam",
  description: "garam이 무엇인지, 계정과 조직이 어떻게 움직이는지 적습니다.",
  alternates: { languages: { en: "/terms" } },
};

export const dynamic = "force-dynamic";

/** Which text is served depends on the day of the request. */
export default function TermsKoPage() {
  return inEffect() ? <NewTermsKo at="" /> : <OldTermsKo at="" />;
}
