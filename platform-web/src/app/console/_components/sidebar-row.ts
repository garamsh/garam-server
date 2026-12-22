/**
 * One row of the sidebar. The page on screen is marked by the one row
 * that leads to it (`aria-current`), in the accent colour.
 */
export const SIDEBAR_ROW =
  "flex h-8 max-md:h-11 min-w-0 items-center gap-2 rounded-md px-2 text-sm text-sidebar-foreground outline-none transition-colors duration-150 hover:bg-sidebar-accent active:bg-sidebar-accent/70 focus-visible:ring-3 focus-visible:ring-ring/50 aria-[current=page]:bg-sidebar-accent aria-[current=page]:font-[550] aria-[current=page]:text-sidebar-accent-foreground has-data-[pending=true]:bg-sidebar-accent has-data-[pending=true]:font-[550] has-data-[pending=true]:text-sidebar-accent-foreground";

/**
 * A small button at the end of an entry's row, a finger's size where
 * the menu is a phone's sheet. Its place is the caller's to set.
 */
export const SIDEBAR_ACTION =
  "absolute top-1 flex size-6 items-center justify-center rounded text-muted-foreground outline-none hover:bg-sidebar-accent hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 max-md:top-0 max-md:size-11";
