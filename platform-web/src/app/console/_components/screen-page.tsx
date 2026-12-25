import { ScreenHead } from "@garam/design/components/screen-head";

import { OpenMenu } from "./tasks/open-menu";

/**
 * A page that opens with the title row the desktop's screens open with.
 * It takes the whole pane, and on a phone its title row is the one bar.
 */
export function ScreenPage({
  title,
  count,
  action,
  children,
}: {
  title: string;
  count?: number;
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  return (
    <div
      data-fill
      className="flex min-h-0 flex-1 flex-col gap-6 px-4 pb-7.5 max-md:gap-4 md:px-10 md:pt-7.5"
    >
      <ScreenHead title={title} count={count} lead={<OpenMenu />}>
        {action}
      </ScreenHead>
      {children}
    </div>
  );
}
