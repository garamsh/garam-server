"use client";

import { CheckIcon, CopyIcon } from "lucide-react";
import dynamic from "next/dynamic";
import { useId, useMemo, useState } from "react";

import { Button } from "@garam/design/ui/button";

import { useTranslator } from "@/lib/messages/locale-context";

import type { Problem } from "./model";

// The editor is loaded on this screen alone, after it is drawn.
const CodeMirror = dynamic(() => import("./code-mirror"), { ssr: false });

const NONE: readonly Problem[] = [];

/**
 * The text of the policy, what the check found and the two actions.
 * With no `onChange` the text is read: it takes no edit and offers the
 * copy alone.
 */
export function CodePanel({
  text,
  onChange,
  onFormat,
  problems = NONE,
  state = "idle",
  error,
}: {
  text: string;
  onChange?: (text: string) => void;
  onFormat?: () => void;
  problems?: readonly Problem[];
  state?: "checking" | "fine" | "faulty" | "unchecked" | "idle";
  /** What a save was refused with. */
  error?: string;
}) {
  const t = useTranslator();
  const title = useId();
  const faults = useId();
  const [copied, setCopied] = useState(false);
  const faultLines = useMemo(
    () => problems.flatMap((one) => (one.line ? [one.line] : [])),
    [problems],
  );

  return (
    <section
      aria-labelledby={title}
      className="overflow-hidden rounded-[10px] border bg-sidebar"
    >
      <div className="flex min-h-11 flex-wrap items-center gap-2 border-b py-1 pr-2.5 pl-[18px] text-muted-foreground">
        <h2 id={title} className="mr-auto">
          {t("permissions.editor.code")}
        </h2>
        <p
          aria-live="polite"
          className="flex items-center gap-1 text-[0.8125rem]"
        >
          {state === "fine" && (
            <span className="flex items-center gap-1.5 text-[color-mix(in_oklab,var(--ok)_70%,var(--foreground))] dark:text-ok">
              <CheckIcon aria-hidden className="size-3.5" />
              {t("permissions.editor.fine")}
            </span>
          )}
          {state === "faulty" && (
            <span className="text-danger">
              {t("permissions.editor.faults", { count: problems.length })}
            </span>
          )}
          {state === "checking" && t("permissions.editor.checking")}
          {state === "unchecked" && t("permissions.editor.unchecked")}
        </p>
        {onFormat && (
          <Button
            type="button"
            variant="outline"
            className="font-normal text-foreground"
            onClick={onFormat}
          >
            {t("permissions.editor.format")}
          </Button>
        )}
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t(
            copied ? "permissions.editor.copied" : "permissions.editor.copy",
          )}
          onClick={async () => {
            await navigator.clipboard.writeText(text);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
          }}
        >
          {copied ? <CheckIcon aria-hidden /> : <CopyIcon aria-hidden />}
        </Button>
      </div>
      <div>
        <CodeMirror
          value={text}
          onChange={onChange}
          faultLines={faultLines}
          invalid={error !== undefined || problems.length > 0}
          describedBy={problems.length > 0 || error ? faults : undefined}
          readOnly={onChange === undefined}
          label={t(
            onChange === undefined
              ? "permissions.versions.cedarAria"
              : "permissions.cedar.label",
          )}
        />
      </div>
      {(problems.length > 0 || error) && (
        <ul
          id={faults}
          className="flex flex-col gap-1 border-t px-4 py-2 text-danger"
        >
          {error && <li role="alert">{error}</li>}
          {problems.map((one, at) => (
            <li key={at}>
              {one.line
                ? `${t("permissions.editor.place", {
                    line: one.line,
                    column: one.column ?? 1,
                  })} ${one.message}`
                : one.message}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
