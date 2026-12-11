/** The widest and narrowest the expanded sidebar can be, in pixels. */
export const SIDEBAR_MIN_WIDTH = 200;
export const SIDEBAR_MAX_WIDTH = 360;

/** The width the sidebar starts at and a double-click returns it to. */
export const SIDEBAR_DEFAULT_WIDTH = 248;

/** Dragging the edge to the left of this collapses the sidebar. */
export const SIDEBAR_COLLAPSE_BELOW = 150;

/** How far one arrow key moves the edge. */
export const SIDEBAR_WIDTH_STEP = 16;

/** The cookie that keeps the width, so the server renders it. */
export const SIDEBAR_WIDTH_COOKIE = "sidebar_width";

/** `width` kept between the narrowest and the widest. */
export function clampSidebarWidth(width: number): number {
  return Math.min(SIDEBAR_MAX_WIDTH, Math.max(SIDEBAR_MIN_WIDTH, width));
}

/** The width a cookie value asks for, or the default for none. */
export function parseSidebarWidth(value: string | undefined): number {
  const width = Number.parseInt(value ?? "", 10);
  return Number.isNaN(width) ? SIDEBAR_DEFAULT_WIDTH : clampSidebarWidth(width);
}
