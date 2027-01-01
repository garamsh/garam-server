import { PRIVACY_EFFECTIVE_DATE } from "../../_components/legal-dates";
import { FirstPrivacy } from "./first-en";
import { FirstPrivacyKo } from "./first-ko";
import { NewPrivacy } from "./new-en";
import { NewPrivacyKo } from "./new-ko";
import { OldPrivacy } from "./old-en";
import { OldPrivacyKo } from "./old-ko";

const TEXTS: Record<
  string,
  Record<"en" | "ko", (props: { at: string }) => React.ReactNode>
> = {
  "2026-12-21": { en: FirstPrivacy, ko: FirstPrivacyKo },
  "2027-01-04": { en: OldPrivacy, ko: OldPrivacyKo },
  [PRIVACY_EFFECTIVE_DATE]: { en: NewPrivacy, ko: NewPrivacyKo },
};

/**
 * The privacy page published for `day`. `at` is what follows the page's
 * own address where it is served.
 */
export function PrivacyEdition({
  day,
  lang,
  at,
}: {
  day: string;
  lang: "en" | "ko";
  at: string;
}) {
  const Text = TEXTS[day]![lang];
  return <Text at={at} />;
}
