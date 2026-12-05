import { PageHeader } from "../page-header";

/**
 * A page listing one kind of object: its header with the count and the
 * primary action, then the filters, then the list itself — a
 * `DataTable`, which brings its own empty state.
 */
export function ListPage({
  title,
  description,
  count,
  primaryAction,
  filters,
  tabbed = false,
  children,
}: {
  title: string;
  description?: string;
  /** Omitted when the list could not be read, so no count is guessed. */
  count?: number;
  primaryAction?: React.ReactNode;
  filters?: React.ReactNode;
  /** Under a section's own title and tabs, which already name the page. */
  tabbed?: boolean;
  children: React.ReactNode;
}) {
  return (
    <div className="flex flex-col gap-6">
      {tabbed ? (
        <div className="flex items-center justify-end gap-2">
          <h2 className="sr-only">{title}</h2>
          {primaryAction}
        </div>
      ) : (
        <PageHeader title={title} description={description} count={count}>
          {primaryAction}
        </PageHeader>
      )}
      {filters && (
        <div className="flex flex-wrap items-center gap-2">{filters}</div>
      )}
      {children}
    </div>
  );
}
