import { cookies } from "next/headers";
import type { ReactNode } from "react";

import { ResizableSidebarProvider } from "./resizable-sidebar-provider";
import { parseSidebarWidth, SIDEBAR_WIDTH_COOKIE } from "./sidebar-width";

// `SidebarProvider` writes this cookie on every toggle without
// exporting its name.
const SIDEBAR_COOKIE = "sidebar_state";

/**
 * ConsoleSidebarProvider seeds the sidebar from the cookie the primitive
 * writes and the one that keeps its width, so a collapsed or resized
 * sidebar is served that way after a reload rather than corrected once
 * the page is interactive. The read sits behind the
 * layout's `<Suspense>` boundary: awaited at layout level it would stop
 * every route's `loading.tsx` streaming (stack-nextjs.md §App Router
 * file conventions, ADR-0011).
 */
export async function ConsoleSidebarProvider({
  children,
}: {
  children: ReactNode;
}) {
  const jar = await cookies();

  return (
    <ResizableSidebarProvider
      defaultOpen={jar.get(SIDEBAR_COOKIE)?.value !== "false"}
      defaultWidth={parseSidebarWidth(jar.get(SIDEBAR_WIDTH_COOKIE)?.value)}
    >
      {children}
    </ResizableSidebarProvider>
  );
}
