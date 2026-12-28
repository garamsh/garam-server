"use client";

import { toMarkdown } from "@garam/design/cowork/editor/markdown.ts";
import {
  discard,
  stranded,
  type Stranded,
} from "@garam/design/cowork/page/use-page.ts";
import { Refusal } from "@garam/design/components/refusal";
import { Button } from "@garam/design/ui/button";
import { useParams } from "next/navigation";
import { useEffect, useState, useSyncExternalStore } from "react";

import type { WebCoworkPort } from "@/features/orgs/actions";
import { useCopy } from "@garam/design/hooks/use-copy";
import { useTranslator } from "@/lib/messages/locale-context";

import { strandedPort } from "./ports";
import { forgetShellPage } from "./report";

/**
 * What stands where the reader has lost an open page: that it is closed
 * to them and, where something they wrote on it was not kept, that
 * writing, to copy or to give up.
 */
export function ClosedPage({ port, id }: { port: WebCoworkPort; id: string }) {
  const t = useTranslator();
  // Held as state, so that giving one up draws the page again.
  const of = () => stranded(port).filter((one) => one.id === id);
  const [writing, setWriting] = useState(of);
  useEffect(() => forgetShellPage(id), [id]);
  return (
    <div className="flex flex-col gap-3 p-6">
      <Refusal>{t("cowork.closed")}</Refusal>
      {writing.map((one) => (
        <Unkept
          key={one.id}
          written={one}
          giveUp={() => {
            discard(port, one.id);
            setWriting(of());
          }}
        />
      ))}
    </div>
  );
}

/**
 * What a page route answers where the reader may not have the page:
 * `children`, or the closed page where this tab holds writing of theirs
 * on it that was never kept.
 */
export function UnlessUnwritten({ children }: { children: React.ReactNode }) {
  const { org, node: id } = useParams<{ org: string; node: string }>();
  // The server answers for no tab, so it holds no one's writing.
  const port = useSyncExternalStore(
    () => () => {},
    () => strandedPort(org, id),
    () => null,
  );
  return port ? <ClosedPage key={id} port={port} id={id} /> : children;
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
