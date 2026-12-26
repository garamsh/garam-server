"use client";

import { XIcon } from "lucide-react";
import { useSyncExternalStore } from "react";

import type { Locale } from "@/lib/locale";
import { isOffered, setOffered, subscribeOffer } from "@/lib/stale-tab";
import { Button } from "@garam/design/ui/button";

const WORDS = {
  en: {
    close: "Close",
    title: "A new version is out",
    reload: "Reload",
  },
  ko: {
    close: "닫기",
    title: "새 버전이 나왔습니다",
    reload: "새로고침",
  },
};

/** Offers the version the server now runs (`lib/stale-tab.ts`). */
export function NewVersion({ locale }: { locale: Locale }) {
  const words = WORDS[locale];
  const offered = useSyncExternalStore(subscribeOffer, isOffered, () => false);
  if (!offered) return null;
  // The site's pin of `@garam/design` has no toast, so this is one of
  // its own, at the same corner.
  return (
    <div
      role="status"
      className="fixed right-4 bottom-4 z-60 flex items-center gap-3 rounded-xl border bg-popover py-3 pr-3 pl-4 text-sm font-medium text-popover-foreground shadow-lg"
    >
      {words.title}
      <Button variant="outline" onClick={() => window.location.reload()}>
        {words.reload}
      </Button>
      <Button
        variant="ghost"
        size="icon-xs"
        aria-label={words.close}
        onClick={() => setOffered(false)}
      >
        <XIcon aria-hidden />
      </Button>
    </div>
  );
}
