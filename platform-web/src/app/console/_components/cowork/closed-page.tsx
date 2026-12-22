"use client";

import { toMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import {
  discard,
  stranded,
  type Stranded,
} from "@garam/design/cowork/page/use-page.ts";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { useEffect, useState } from "react";

import type { WebCoworkPort } from "@/features/orgs/actions";
import { useCopy } from "@/hooks/use-copy";
import { useTranslator } from "@/lib/messages/locale-context";

import { forgetShellPage } from "./report";

/**
 * What stands where the reader has lost an open page: that it is closed
 * to them and, where something they wrote on it was not kept, that
 * writing, to copy or to give up.
 */
export function ClosedPage({ port, id }: { port: WebCoworkPort; id: string }) {
  const t = useTranslator();
  const [, setGivenUp] = useState(0);
  useEffect(() => forgetShellPage(id), [id]);
  return (
    <div className="flex flex-col gap-3 p-6">
      <Refusal>{t("cowork.closed")}</Refusal>
      {stranded(port)
        .filter((one) => one.id === id)
        .map((one) => (
          <Unkept
            key={one.id}
            written={one}
            giveUp={() => {
              discard(port, one.id);
              setGivenUp((n) => n + 1);
            }}
          />
        ))}
    </div>
  );
}

function Unkept({
  written,
  giveUp,
}: {
  written: Stranded;
  giveUp: () => void;
}) {
  const t = useTranslator();
  const text = [written.title, toMarkdown(written.blocks, () => "")]
    .filter(Boolean)
    .join("\n\n");
  const { outcome, copy } = useCopy(text);
  return (
    <section
      aria-label={t("cowork.closed.written")}
      className="flex flex-col gap-2 text-sm"
    >
      <p>{t("cowork.closed.written")}</p>
      <pre className="max-h-64 overflow-auto rounded-md bg-muted p-3 whitespace-pre-wrap">
        {text}
      </pre>
      <div className="flex items-center justify-end gap-2">
        <span aria-live="polite" className="text-xs text-muted-foreground">
          {outcome === "copied"
            ? t("shared.copied")
            : outcome === "failed"
              ? t("shared.copyFailed")
              : ""}
        </span>
        <Button variant="outline" size="sm" onClick={copy}>
          {t("cowork.closed.copy")}
        </Button>
        <Button variant="ghost" size="sm" onClick={giveUp}>
          {t("cowork.closed.discard")}
        </Button>
      </div>
    </section>
  );
}
