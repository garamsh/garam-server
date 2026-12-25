"use client";

import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { createCoworkPort } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";
import { ScreenAction } from "@garam/design/components/screen-head";
import { Button } from "@garam/design/ui/button";

import { coworkHref } from "./links";
import { notify } from "./toasts";

/** Makes a page at the top of the Cowork, after the last, and opens it. */
export function NewPageButton({
  org,
  after,
  timeZone,
  bar = false,
}: {
  org: string;
  after?: string;
  timeZone: string;
  /** In the title row, where a phone shows it as a plus alone. */
  bar?: boolean;
}) {
  const t = useTranslator();
  const router = useRouter();
  const hydrated = useHydrated();
  const [making, setMaking] = useState(false);
  const port = useMemo(
    () => createCoworkPort(org, { timeZone }),
    [org, timeZone],
  );
  const Offered = bar ? ScreenAction : Button;
  return (
    <Offered
      variant="outline"
      disabled={!hydrated || making}
      onClick={async () => {
        setMaking(true);
        try {
          const made = await port.createPage(null, after);
          router.push(coworkHref(org, made.id));
        } catch (error) {
          notify(error instanceof Error ? error.message : String(error));
          setMaking(false);
        }
      }}
    >
      {t("cowork.w.newPage")}
    </Offered>
  );
}
