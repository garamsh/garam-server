import { Suspense } from "react";

import { TooltipProvider } from "@garam/design/ui/tooltip";

import { CommandPalette } from "./_components/command-palette";
import { ConsoleCommand } from "./_components/console-command";
import { ConsoleMessageToasts } from "./_components/message-toasts";
import { ConsoleShell } from "./_components/console-shell";
import { ConsoleCrumbs } from "./_components/frame/crumbs";
import { ConsoleToaster } from "./_components/console-toaster";
import { HeldConsole } from "./_components/held-account";
import { Toasts } from "./_components/cowork/toasts";
import { ShellSidebarFallback } from "./_components/shell-sidebar";
import { SignInLine } from "./_components/sign-in-line";
import { SkipLink } from "./_components/skip-link";
import { TermsLine } from "./_components/terms-line";
import { UndoToasts } from "./_components/undo-toast";

/**
 * The authenticated shell (ADR-0011): a link past the shell to the
 * page, the one sidebar (ADR-0355), or below 768 pixels the bar that
 * opens it, the command palette on its shortcut, and the page. No
 * floating Chats sits over the page (ADR-0354). Every read it needs
 * sits behind `<Suspense>` — the uncached `/me` and `/orgs` reads —
 * because awaiting one at this level would block the whole segment and
 * no route's `loading.tsx` could stream (stack-nextjs.md §App Router
 * file conventions). A page that marks itself `data-fill` takes the
 * whole pane, with no margin and no widest line. The line about new
 * terms and the one about a changed way to sign in stand above the page;
 * a page that marks itself `data-pinned` takes one screen's height, so
 * the lines and it share that screen.
 */
export default function ConsoleLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <TooltipProvider delayDuration={300}>
      <HeldConsole>
        <ConsoleToaster>
          <UndoToasts>
            <div
              data-console-root=""
              className="group/console flex min-h-svh flex-col has-[[data-pinned]]:has-[[data-top-line]]:h-dvh md:flex-row"
            >
              <SkipLink />
              <Suspense fallback={<ShellSidebarFallback />}>
                <ConsoleShell />
              </Suspense>
              <div
                data-console-column=""
                className="flex min-h-0 min-w-0 flex-1 flex-col"
              >
                <Suspense fallback={<CommandPalette orgs={[]} />}>
                  <ConsoleCommand />
                </Suspense>
                <Suspense fallback={null}>
                  <TermsLine place="top" />
                </Suspense>
                <Suspense fallback={null}>
                  <SignInLine />
                </Suspense>
                <Suspense fallback={null}>
                  <ConsoleCrumbs />
                </Suspense>
                <main
                  id="main"
                  tabIndex={-1}
                  className="mx-auto flex w-full max-w-content flex-1 flex-col gap-8 px-4 py-6 md:px-10 md:py-10 has-[[data-fill]]:max-w-none has-[[data-fill]]:p-0 has-[[data-wide]]:max-w-none group-has-[[data-top-line]]/console:has-[[data-pinned]]:min-h-0 focus:outline-none"
                >
                  {children}
                </main>
              </div>
            </div>
          </UndoToasts>
          <Toasts />
          <Suspense fallback={null}>
            <ConsoleMessageToasts />
          </Suspense>
        </ConsoleToaster>
      </HeldConsole>
    </TooltipProvider>
  );
}
