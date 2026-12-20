import Link from "next/link";

import { Button } from "@garam/design/ui/button";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

/**
 * Answers both `notFound()` and an unmatched URL (stack-nextjs.md
 * §App Router file conventions).
 */
export default async function NotFound() {
  const t = translator(await readLocale());
  return (
    <main className="flex flex-1 flex-col items-center justify-center gap-4 p-6">
      <h1 className="font-heading text-2xl font-semibold">
        {t("shared.notFoundShort")}
      </h1>
      <p className="text-sm text-muted-foreground">
        {t("shared.notFoundHome")}
      </p>
      <Button asChild variant="outline">
        <Link href="/">{t("shared.backHome")}</Link>
      </Button>
    </main>
  );
}
