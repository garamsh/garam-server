"use client";

import type { ExcalidrawElement } from "@excalidraw/excalidraw/element/types";
import { Plus } from "lucide-react";
import {
  lazy,
  Suspense,
  useEffect,
  useRef,
  useState,
  useTransition,
} from "react";

import { changeCoworkBody } from "@/features/orgs/actions";
import { useHydrated } from "@/hooks/use-hydrated";
import { EMBEDDABLE } from "@/lib/embeds";
import {
  MAX_CANVAS_PAGES,
  canvasProblem,
  canvasToEdit,
  encodeCanvas,
  newPage,
  type CanvasPage,
} from "@/lib/canvas-document";
import { keepFontsLocal } from "@/lib/local-fonts";
import { useLocale, useTranslator } from "@/lib/messages/locale-context";
import { keepsWriting } from "@/lib/stale-tab";
import { refuseUnsent } from "@/lib/unsent-action";
import { Button } from "@garam/design/ui/button";

// Excalidraw is large and only an edited canvas needs it. Its fonts
// are served by this app (`app/excalidraw/fonts`), so a canvas draws
// without reaching another site.
const Board = lazy(async () => {
  (window as { EXCALIDRAW_ASSET_PATH?: string }).EXCALIDRAW_ASSET_PATH =
    "/excalidraw/";
  keepFontsLocal(window);
  const { Excalidraw } = await import("./excalidraw-board");
  return { default: Excalidraw };
});

const darkNow = () => document.documentElement.classList.contains("dark");

// What a set of elements is, by id and version: Excalidraw raises an
// element's version with every change to it.
const signature = (elements: readonly ExcalidrawElement[]) =>
  elements.map((e) => `${e.id}:${e.version}`).join(",");

/**
 * The pages of a canvas node drawn with Excalidraw, the editor the
 * desktop draws with (ADR-0285). What is drawn stays here until Save
 * writes the canvas as the node's body over the version it was opened
 * at, which the platform merges line by line into what others saved
 * since (ADR-0287); Cancel leaves the node as it was.
 */
export function CanvasEditor({
  org,
  id,
  version,
  pages: opened,
  onClose,
  onSaved,
}: {
  org: string;
  id: string;
  version: number;
  pages: readonly CanvasPage[];
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const t = useTranslator();
  const locale = useLocale();
  const [pages, setPages] = useState<readonly CanvasPage[]>(opened);
  const [current, setCurrent] = useState(opened[0].id);
  const [changed, setChanged] = useState(false);
  const [refused, setRefused] = useState<string>();
  const [saving, startSaving] = useTransition();
  const [dark, setDark] = useState(darkNow);
  // The elements the board last reported, so the report Excalidraw
  // makes as it opens a page is not taken for a change.
  const known = useRef("");
  // What is drawn is nowhere but here until it is saved.
  useEffect(() => {
    if (!changed) return;
    return keepsWriting({
      held: async () => "unkept",
      words: () =>
        pages
          .flatMap((p) => p.elements)
          .flatMap((e) => (e.type === "text" && !e.isDeleted ? [e.text] : []))
          .join("\n"),
    });
  }, [changed, pages]);

  useEffect(() => {
    const watch = new MutationObserver(() => setDark(darkNow()));
    watch.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ["class"],
    });
    return () => watch.disconnect();
  }, []);

  const page = pages.find((p) => p.id === current) ?? pages[0];
  const problem = canvasProblem(pages);
  const said = problem ? t(problem.word, problem.values) : refused;

  const draw = (
    elements: readonly ExcalidrawElement[],
    state: { newElement?: unknown; multiElement?: unknown },
  ) => {
    // Excalidraw reports every move of the pen; a stroke or a line
    // still being drawn is taken once it is done.
    if (state.newElement || state.multiElement) return;
    const kept = elements.filter((e) => !e.isDeleted);
    const reported = signature(kept);
    if (reported === known.current) return;
    known.current = reported;
    if (reported === signature(page.elements.filter((e) => !e.isDeleted)))
      return;
    setPages((all) =>
      all.map((p) => (p.id === page.id ? { ...p, elements: kept } : p)),
    );
    setChanged(true);
    setRefused(undefined);
  };

  const open = (next: string) => {
    known.current = "";
    setCurrent(next);
  };

  const add = () => {
    const added = newPage(
      t("cowork.canvas.newPage", { number: pages.length + 1 }),
    );
    setPages((all) => [...all, added]);
    setChanged(true);
    open(added.id);
  };

  const save = () =>
    startSaving(async () => {
      const form = new FormData();
      form.set("org", org);
      form.set("id", id);
      form.set("version", String(version));
      form.set("body", encodeCanvas(pages));
      const state = await refuseUnsent(changeCoworkBody)(
        { status: "idle" },
        form,
      );
      if (state.status === "done") {
        // What was saved is read before the editor closes, so the drawing
        // behind it is never the one before.
        await onSaved();
        onClose();
      } else if (state.status === "error") setRefused(state.message);
    });

  return (
    <section
      aria-label={t("cowork.canvas.editor")}
      className="flex flex-col gap-2"
    >
      <div className="flex flex-wrap items-center gap-1">
        <div
          role="tablist"
          aria-label={t("cowork.canvas.pages")}
          className="flex items-center gap-1 overflow-x-auto"
        >
          {pages.map((p) => (
            <Button
              key={p.id}
              type="button"
              role="tab"
              aria-selected={p.id === page.id}
              variant={p.id === page.id ? "secondary" : "ghost"}
              size="sm"
              onClick={() => open(p.id)}
            >
              {p.name}
            </Button>
          ))}
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t("cowork.canvas.addPage")}
            disabled={saving || pages.length >= MAX_CANVAS_PAGES}
            onClick={add}
          >
            <Plus aria-hidden />
          </Button>
        </div>
        <div className="ml-auto flex items-center gap-2">
          {changed && !said && (
            <span className="text-xs text-muted-foreground">
              {t("cowork.canvas.unsaved")}
            </span>
          )}
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={saving}
            onClick={onClose}
          >
            {t("cowork.dismiss")}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={saving || !changed || Boolean(problem)}
            onClick={save}
          >
            {saving ? t("cowork.pending") : t("cowork.save")}
          </Button>
        </div>
      </div>
      {said && (
        <p role="alert" className="text-xs text-destructive">
          {said}
        </p>
      )}
      <div className="h-[32rem] overflow-hidden rounded-xl border">
        <Suspense fallback={null}>
          <Board
            key={page.id}
            initialData={{ elements: page.elements, scrollToContent: true }}
            viewModeEnabled={saving}
            validateEmbeddable={EMBEDDABLE}
            theme={dark ? "dark" : "light"}
            langCode={locale === "ko" ? "ko-KR" : "en"}
            onChange={(elements, state) => draw(elements, state)}
            UIOptions={{
              canvasActions: {
                loadScene: false,
                export: false,
                saveToActiveFile: false,
              },
              // A canvas's images stay where they were drawn
              // (ADR-0300); the console adds none.
              tools: { image: false },
            }}
          />
        </Suspense>
      </div>
    </section>
  );
}

/**
 * A canvas node's body where it may be changed: the pages as drawn
 * (`children`) with Edit canvas, which opens the editor in their place.
 * A body that does not read as a canvas offers no editor, so it is never
 * written over.
 */
export function CanvasSection({
  org,
  id,
  version,
  content,
  onSaved,
  children,
}: {
  org: string;
  id: string;
  version: number;
  content: string;
  onSaved: () => Promise<void>;
  children: React.ReactNode;
}) {
  const t = useTranslator();
  const hydrated = useHydrated();
  // The pages and the version they were read at, both as they stood when
  // Edit was pressed: what is saved goes over that reading, and what
  // others save from then on is merged with it, not written over.
  const [editing, setEditing] = useState<{
    pages: readonly CanvasPage[];
    version: number;
  }>();
  const pages = canvasToEdit(content);
  if (editing) {
    return (
      <CanvasEditor
        org={org}
        id={id}
        version={editing.version}
        pages={editing.pages}
        onClose={() => setEditing(undefined)}
        onSaved={onSaved}
      />
    );
  }
  return (
    <div className="flex flex-col gap-3">
      {pages && (
        <div>
          <Button
            type="button"
            disabled={!hydrated}
            onClick={() => setEditing({ pages, version })}
          >
            {t("cowork.canvas.edit")}
          </Button>
        </div>
      )}
      {children}
    </div>
  );
}
