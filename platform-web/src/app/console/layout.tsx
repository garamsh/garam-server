import { Suspense } from "react";

import { TooltipProvider } from "@garam/design/ui/tooltip";

import { ChatDock } from "./_components/chat-dock";
import { CommandPalette } from "./_components/command-palette";
import { ConsoleCommand } from "./_components/console-command";
import { ConsoleShell } from "./_components/console-shell";
import { ShellRailFallback } from "./_components/shell-rail";
import { SkipLink } from "./_components/skip-link";

/**
 * The authenticated shell (ADR-0011): a link past the shell to the
 * page, the 64px rail and the list
 * column of mockup 8, the command palette on its shortcut, the floating
 * Chats (ADR-0276), and the page. There is no top bar and no
 * breadcrumb: the column's top row is the way back. Every read it needs sits behind
 * `<Suspense>` — the uncached `/me` and `/orgs` reads — because
 * awaiting one at this level would block the whole segment and no
 * route's `loading.tsx` could stream (stack-nextjs.md §App Router file
 * conventions).
 */
export default function ConsoleLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <TooltipProvider delayDuration={300}>
      <div className="flex min-h-svh">
        <SkipLink />
        <Suspense fallback={<ShellRailFallback />}>
          <ConsoleShell />
        </Suspense>
        <div className="flex min-w-0 flex-1 flex-col">
          <Suspense fallback={<CommandPalette orgs={[]} />}>
            <ConsoleCommand />
          </Suspense>
          <main
            id="main"
            tabIndex={-1}
            className="mx-auto flex w-full max-w-content flex-1 flex-col gap-6 px-4 py-6 md:px-8 md:py-8 focus:outline-none"
          >
            {children}
          </main>
        </div>
        <ChatDock />
      </div>
    </TooltipProvider>
  );
}
