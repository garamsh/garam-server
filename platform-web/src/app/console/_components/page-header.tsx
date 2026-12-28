/**
 * The title block every console page opens with: the title, a sentence
 * only where the page's action is not self-evident (ADR-0116), and the
 * page's primary action at the end of the row.
 */
export function PageHeader({
  title,
  description,
  count,
  actionsStay,
  children,
}: {
  title: string;
  description?: React.ReactNode;
  /**
   * How many entries a list page holds, shown beside its title. None is
   * shown at zero: the page's empty state says it once.
   */
  count?: number;
  /**
   * Keeps the actions at the top right past a phone's width, wrapping
   * a long description in the width left.
   */
  actionsStay?: boolean;
  children?: React.ReactNode;
}) {
  return (
    <div
      data-page-head=""
      className="flex flex-wrap items-start justify-between gap-x-4 gap-y-3"
    >
      <div
        className={`flex min-w-0 flex-col gap-1${actionsStay ? " sm:flex-1" : ""}`}
      >
        <h1 className="flex items-baseline gap-2 screen-title">
          {title}
          {count !== undefined && count > 0 && (
            <span className="text-sm font-normal text-muted-foreground tabular-nums">
              {count}
            </span>
          )}
        </h1>
        {description && <p className="text-muted-foreground">{description}</p>}
      </div>
      {children && (
        <div className="flex shrink-0 items-center gap-2">{children}</div>
      )}
    </div>
  );
}
