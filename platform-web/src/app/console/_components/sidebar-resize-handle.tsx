"use client";

import { useRef } from "react";

import { useSidebar } from "@garam/design/ui/sidebar";

import { useSidebarWidth } from "./resizable-sidebar-provider";
import {
  clampSidebarWidth,
  SIDEBAR_COLLAPSE_BELOW,
  SIDEBAR_DEFAULT_WIDTH,
  SIDEBAR_MAX_WIDTH,
  SIDEBAR_MIN_WIDTH,
  SIDEBAR_WIDTH_STEP,
} from "./sidebar-width";

/**
 * The sidebar's right edge. Dragging it sets the width, or collapses the
 * sidebar when dragged far enough left; a double-click returns it to the
 * default; the left and right arrows move it a step.
 */
export function SidebarResizeHandle() {
  const { open, setOpen, isMobile } = useSidebar();
  const { width, setWidth, setResizing } = useSidebarWidth();
  const dragging = useRef(false);

  if (isMobile) return null;

  function dragTo(x: number) {
    if (x < SIDEBAR_COLLAPSE_BELOW) {
      if (open) setOpen(false);
      return;
    }
    if (!open) setOpen(true);
    setWidth(clampSidebarWidth(Math.round(x)));
  }

  function stop() {
    dragging.current = false;
    setResizing(false);
  }

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize sidebar"
      aria-valuenow={width}
      aria-valuemin={SIDEBAR_MIN_WIDTH}
      aria-valuemax={SIDEBAR_MAX_WIDTH}
      tabIndex={0}
      onPointerDown={(event) => {
        if (event.button !== 0) return;
        event.preventDefault();
        event.currentTarget.setPointerCapture?.(event.pointerId);
        dragging.current = true;
        setResizing(true);
      }}
      onPointerMove={(event) => {
        if (dragging.current) dragTo(event.clientX);
      }}
      onPointerUp={stop}
      onPointerCancel={stop}
      onDoubleClick={() => {
        setOpen(true);
        setWidth(SIDEBAR_DEFAULT_WIDTH);
      }}
      onKeyDown={(event) => {
        if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
        event.preventDefault();
        const step =
          event.key === "ArrowLeft" ? -SIDEBAR_WIDTH_STEP : SIDEBAR_WIDTH_STEP;
        if (!open) {
          if (step > 0) setOpen(true);
          return;
        }
        setWidth(clampSidebarWidth(width + step));
      }}
      className="absolute inset-y-0 -right-1 z-20 w-2 cursor-col-resize touch-none outline-none after:absolute after:inset-y-0 after:left-1/2 after:w-0.5 hover:after:bg-sidebar-border focus-visible:after:bg-sidebar-ring"
    />
  );
}
