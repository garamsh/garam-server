"use client";

import { Download } from "lucide-react";
import { type MouseEvent, useState } from "react";

import { Button } from "@garam/design/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from "@garam/design/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from "@garam/design/ui/dropdown-menu";

import { useHydrated } from "@/hooks/use-hydrated";
import { useTranslator } from "@/lib/messages/locale-context";

/**
 * Prints the HTML export of a page from a frame of its own, so the
 * person saves it as a PDF from the print dialog (ADR-0299). The frame
 * runs nothing: it may print, and nothing else.
 */
async function printPdf(href: string) {
  const response = await fetch(`${href}?format=html`);
  if (!response.ok) throw new Error(String(response.status));
  const html = await response.text();
  const frame = document.createElement("iframe");
  frame.setAttribute("sandbox", "allow-modals allow-same-origin");
  frame.setAttribute("aria-hidden", "true");
  frame.style.position = "fixed";
  frame.style.width = "0";
  frame.style.height = "0";
  frame.style.border = "0";
  frame.srcdoc = html;
  frame.onload = () => {
    frame.contentWindow?.print();
    setTimeout(() => frame.remove(), 60_000);
  };
  document.body.appendChild(frame);
}

/**
 * A page's export to Markdown, PDF or HTML, from its Share dialog.
 * `href` is the export route, which takes `?format=`.
 */
export function ExportDialog({
  href,
  before,
  open,
  close,
}: {
  href: string;
  // Saves what was typed, and rejects with the words for why it cannot.
  before: () => Promise<void>;
  open: boolean;
  close: () => void;
}) {
  const t = useTranslator();
  const [failed, setFailed] = useState<string>();
  // Runs `give` once what was typed is saved.
  const saved = (give: () => unknown) => {
    setFailed(undefined);
    before().then(
      () =>
        Promise.resolve(give()).then(close, () =>
          setFailed(t("cowork.export.failed")),
        ),
      (error: unknown) =>
        setFailed(
          error instanceof Error ? error.message : t("cowork.export.failed"),
        ),
    );
  };
  const file = (format: string) => (event: MouseEvent) => {
    event.preventDefault();
    saved(() => {
      const link = document.createElement("a");
      link.href = `${href}?format=${format}`;
      link.download = "";
      link.click();
    });
  };
  return (
    <Dialog
      open={open}
      onOpenChange={(on) => {
        if (on) return;
        setFailed(undefined);
        close();
      }}
    >
      <DialogContent
        className="max-w-md gap-3"
        onCloseAutoFocus={(e) => {
          // The menu item that opened it is gone by now.
          e.preventDefault();
          document.querySelector<HTMLElement>("[data-page-more]")?.focus();
        }}
      >
        <DialogTitle>{t("cowork.export")}</DialogTitle>
        <DialogDescription className="sr-only">
          {t("cowork.export")}
        </DialogDescription>
        <div className="flex flex-col items-start gap-1">
          <Button variant="ghost" asChild>
            <a
              href={`${href}?format=markdown`}
              download
              onClick={file("markdown")}
            >
              {t("cowork.export.markdown")}
            </a>
          </Button>
          <Button variant="ghost" onClick={() => saved(() => printPdf(href))}>
            {t("cowork.export.pdf")}
          </Button>
          <Button variant="ghost" asChild>
            <a href={`${href}?format=html`} download onClick={file("html")}>
              {t("cowork.export.html")}
            </a>
          </Button>
        </div>
        {failed && (
          <p role="alert" className="text-sm text-destructive">
            {failed}
          </p>
        )}
      </DialogContent>
    </Dialog>
  );
}

/**
 * The export of a page shared with the reader, whose screen has no ⋯
 * menu: Markdown, PDF or HTML. `href` is the export route, which takes
 * `?format=`.
 */
export function ExportMenu({ href }: { href: string }) {
  const t = useTranslator();
  const hydrated = useHydrated();
  const [failed, setFailed] = useState(false);
  return (
    <div className="flex items-center gap-2">
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" disabled={!hydrated}>
            <Download aria-hidden />
            {t("cowork.export")}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-48">
          <DropdownMenuLabel>{t("cowork.export")}</DropdownMenuLabel>
          <DropdownMenuItem asChild>
            <a href={`${href}?format=markdown`} download>
              <Download aria-hidden />
              {t("cowork.export.markdown")}
            </a>
          </DropdownMenuItem>
          <DropdownMenuItem
            onSelect={() => {
              setFailed(false);
              printPdf(href).catch(() => setFailed(true));
            }}
          >
            <Download aria-hidden />
            {t("cowork.export.pdf")}
          </DropdownMenuItem>
          <DropdownMenuItem asChild>
            <a href={`${href}?format=html`} download>
              <Download aria-hidden />
              {t("cowork.export.html")}
            </a>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {failed && (
        <span role="alert" className="text-sm text-destructive">
          {t("cowork.export.failed")}
        </span>
      )}
    </div>
  );
}
