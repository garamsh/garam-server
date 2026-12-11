"use client";

import { createContext, useContext, useState } from "react";

import { SidebarProvider } from "@garam/design/ui/sidebar";

import { SIDEBAR_WIDTH_COOKIE } from "./sidebar-width";

const COOKIE_MAX_AGE = 60 * 60 * 24 * 365;

type SidebarWidth = {
  width: number;
  setWidth: (width: number) => void;
  setResizing: (resizing: boolean) => void;
};

const SidebarWidthContext = createContext<SidebarWidth | null>(null);

/** The expanded sidebar's width, and the way to change it. */
export function useSidebarWidth(): SidebarWidth {
  const context = useContext(SidebarWidthContext);
  if (!context) {
    throw new Error("useSidebarWidth needs a ResizableSidebarProvider.");
  }
  return context;
}

/**
 * The sidebar provider with a width the visitor can change, kept in a
 * cookie. While the edge is dragged the sidebar follows the pointer
 * without its collapse animation.
 */
export function ResizableSidebarProvider({
  defaultOpen,
  defaultWidth,
  children,
}: {
  defaultOpen: boolean;
  defaultWidth: number;
  children: React.ReactNode;
}) {
  const [width, setWidthState] = useState(defaultWidth);
  const [resizing, setResizing] = useState(false);
  function setWidth(next: number) {
    setWidthState(next);
    document.cookie = `${SIDEBAR_WIDTH_COOKIE}=${next}; path=/; max-age=${COOKIE_MAX_AGE}`;
  }
  return (
    <SidebarWidthContext.Provider value={{ width, setWidth, setResizing }}>
      <SidebarProvider
        defaultOpen={defaultOpen}
        data-resizing={resizing || undefined}
        className="data-resizing:select-none data-resizing:**:transition-none"
        style={
          {
            "--sidebar-width": `${width}px`,
            "--sidebar-width-icon": "4rem",
          } as React.CSSProperties
        }
      >
        {children}
      </SidebarProvider>
    </SidebarWidthContext.Provider>
  );
}
