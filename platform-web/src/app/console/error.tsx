"use client";

import Link from "next/link";
import { RotateCw } from "lucide-react";
import { useEffect } from "react";

import { isLostConnection, retryOnceBack } from "@/lib/lost-connection";
import { useTranslator } from "@/lib/messages/locale-context";
import { Button } from "@garam/design/ui/button";

import { dropNewFolder } from "./_components/cowork/new-page";

/**
 * The console's error boundary: a page below the shell failed while it
 * rendered, and the shell stays standing around this. It says what
 * happened in words and never the thrown message, which is for the
 * server log; the digest is what matches that log, so it is offered as
 * a reference (stack-nextjs.md §Errors — returned, thrown, or caught).
 * A page whose connection was lost says that, and is read again by
 * itself as the connection is back.
 */
export default function ConsoleError({
  error,
  retry,
}: {
  error: Error & { digest?: string };
  retry: () => void;
}) {
  const t = useTranslator();
  const lost = isLostConnection(error);
  // A screen that failed to read answers no request made of it.
  useEffect(dropNewFolder, []);
  useEffect(
    () => (lost ? retryOnceBack(retry) : undefined),
    [lost, error, retry],
  );
  return (
    <section
      role="alert"
      aria-labelledby="console-error-title"
      className="flex max-w-lg flex-col items-start gap-4"
    >
      <div className="flex flex-col gap-1.5">
        <h1 id="console-error-title" className="text-2xl tracking-tight">
          {t("console.error.title")}
        </h1>
        <p className="text-muted-foreground">
          {t(lost ? "console.error.lost" : "console.error.body")}
        </p>
      </div>
      {error.digest && (
        <p className="text-muted-foreground">
          {t("console.error.reference")}{" "}
          <code className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground">
            {error.digest}
          </code>
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="button" onClick={retry}>
          <RotateCw />
          {t("shared.tryAgain")}
        </Button>
        <Button asChild variant="outline">
          <Link href="/console/orgs">{t("shared.yourOrganizations")}</Link>
        </Button>
      </div>
    </section>
  );
}
