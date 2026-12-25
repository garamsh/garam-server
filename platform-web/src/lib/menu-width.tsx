"use client";

import { createContext, useContext } from "react";

import { MENU_WIDTH } from "@garam/design/menu/width.ts";

const MenuWidthContext = createContext(MENU_WIDTH.start);

/**
 * The width the request's cookie kept for the menu's column (ADR-0423),
 * so the column and its skeleton are drawn at it from the start.
 */
export function MenuWidthProvider({
  width,
  children,
}: {
  width: number;
  children: React.ReactNode;
}) {
  return <MenuWidthContext value={width}>{children}</MenuWidthContext>;
}

export function useServedMenuWidth(): number {
  return useContext(MenuWidthContext);
}
