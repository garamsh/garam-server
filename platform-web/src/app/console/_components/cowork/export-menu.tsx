"use client";

import { Download } from "lucide-react";
import { useState } from "react";

import { Button } from "@garam/design/ui/button";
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
 * The page's ⋯ menu of mockup 14 screen 09: Export to Markdown, PDF or
 * HTML. `href` is the export route, which takes `?format=`.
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
