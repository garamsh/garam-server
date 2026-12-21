import {
  API_UNREACHABLE_TITLE,
  ApiUnreachableReason,
} from "@garam/design/components/api-unreachable";
import { Card, CardHeader } from "@garam/design/ui/card";

import type { Locale } from "@/lib/locale";

/**
 * What a sign-in shell route shows in place of its form when the API
 * did not answer. Every way in from here runs through it, so offering
 * the form would be offering a door that is shut. The brand above the
 * card leads home.
 */
export function ApiUnreachableCard({
  subject,
  locale,
}: {
  subject: { en: string; ko: string };
  locale: Locale;
}) {
  return (
    <Card className="w-full max-w-sm [--card-spacing:--spacing(6)]">
      <CardHeader className="gap-2">
        <h1 className="text-2xl font-semibold tracking-tight">
          {locale === "ko"
            ? "지금은 garam에 연결할 수 없습니다"
            : API_UNREACHABLE_TITLE}
        </h1>
        <p className="text-pretty text-muted-foreground">
          {locale === "ko" ? (
            `${subject.ko}을 열 수 없습니다. 잠시 뒤 다시 시도하세요.`
          ) : (
            <ApiUnreachableReason subject={subject.en} />
          )}
        </p>
      </CardHeader>
    </Card>
  );
}
