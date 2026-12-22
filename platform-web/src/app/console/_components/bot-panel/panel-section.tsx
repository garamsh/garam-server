import { ChevronRight } from "lucide-react";
import { useId } from "react";

/** One open section of the profile, under its muted heading. */
export function PanelSection({
  title,
  action,
  children,
}: {
  title: string;
  /** The control at the end of the heading's row. */
  action?: React.ReactNode;
  children: React.ReactNode;
}) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="border-t py-3.5">
      <div className="mb-1.5 flex min-h-6 items-center justify-between gap-2">
        <h3 id={id} className="text-xs font-semibold text-muted-foreground">
          {title}
        </h3>
        {action}
      </div>
      {children}
    </section>
  );
}

/** A longer part of the profile, folded under its title. */
export function PanelFold({
  title,
  open = false,
  children,
}: {
  title: string;
  open?: boolean;
  children: React.ReactNode;
}) {
  return (
    <details open={open} className="group border-t">
      <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-md text-xs font-semibold text-muted-foreground outline-none select-none hover:text-foreground focus-visible:ring-3 focus-visible:ring-ring/50 [&::-webkit-details-marker]:hidden">
        <ChevronRight
          aria-hidden
          className="size-4 transition-transform duration-200 group-open:rotate-90"
        />
        {title}
      </summary>
      <div className="pb-3.5">{children}</div>
    </details>
  );
}
