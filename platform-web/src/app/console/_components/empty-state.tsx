import type { LucideIcon } from "lucide-react";

import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from "@garam/design/ui/empty";

/**
 * What a console section shows instead of an empty list (ADR-0116):
 * the section's icon drawn large and soft, one line, a short line under
 * it where the caller gives one, and the page's primary action where it
 * has one, in the middle of the pane with no box around it (ADR-0358).
 */
export function EmptyState({
  icon: Icon,
  title,
  description,
  action,
}: {
  icon: LucideIcon;
  title: string;
  /** One short line on what lands here; left out where none helps. */
  description?: string;
  action?: React.ReactNode;
}) {
  return (
    <Empty className="min-h-[50vh] gap-3 py-12">
      <EmptyHeader className="gap-1">
        <EmptyMedia className="mb-3 size-24 rounded-3xl bg-primary/10 text-primary/70 [&_svg]:size-10 [&_svg]:stroke-[1.5]">
          <Icon aria-hidden />
        </EmptyMedia>
        <EmptyTitle className="text-base font-semibold">{title}</EmptyTitle>
        {description && (
          <EmptyDescription className="text-[0.84375rem]">
            {description}
          </EmptyDescription>
        )}
      </EmptyHeader>
      {action && <EmptyContent className="mt-1">{action}</EmptyContent>}
    </Empty>
  );
}
