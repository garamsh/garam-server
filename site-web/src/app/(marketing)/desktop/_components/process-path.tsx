import { ArrowRight } from "lucide-react";

import { Badge } from "@garam/design/ui/badge";

/**
 * A product's processes, each with its owner. The owners are named and
 * never typed: no product view of the app says which participant is a
 * person and which a bot (ADR-0219 decision 3).
 */
const PROCESSES = [
  { name: "Draft", owner: "writer" },
  { name: "Review", owner: "you" },
  { name: "Publish", owner: "publisher" },
];

/** One item's moves, as the app's item view lists them. */
const MOVES = [
  { from: "Draft", to: "Review", by: "writer", outcome: "you were notified" },
  {
    from: "Review",
    to: "Publish",
    by: "you",
    outcome: "publisher woke with a task",
  },
];

/** Shows an item handed along a process path, waking each next owner. */
export function ProcessPath() {
  return (
    <figure className="overflow-hidden rounded-xl border border-border bg-card">
      <div className="flex items-center gap-3 border-b border-border bg-muted/40 px-4 py-2.5">
        <span className="truncate text-xs font-semibold">Release notes</span>
        <span className="ml-auto truncate text-xs text-muted-foreground">
          managed by writer
        </span>
      </div>
      <ol className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-4">
        {PROCESSES.map(({ name, owner }, index) => (
          <li key={name} className="flex items-center gap-2">
            {index > 0 && (
              <ArrowRight
                aria-hidden
                className="size-3.5 text-muted-foreground"
              />
            )}
            <span className="flex flex-col gap-0.5 rounded-md border border-border bg-background px-3 py-2">
              <span className="text-sm font-medium">{name}</span>
              <span className="font-mono text-xs text-muted-foreground">
                {owner}
              </span>
            </span>
          </li>
        ))}
      </ol>
      <div className="flex flex-col gap-3 px-4 py-4">
        <span className="flex items-center gap-2">
          <span className="text-sm font-medium">v0.1 notes</span>
          <Badge variant="secondary">open</Badge>
          <span className="ml-auto text-xs text-muted-foreground">
            at Publish
          </span>
        </span>
        <ul className="flex flex-col gap-1.5 text-xs">
          {MOVES.map(({ from, to, by, outcome }) => (
            <li key={to} className="flex flex-wrap items-baseline gap-x-2">
              <span className="font-mono text-muted-foreground">
                {from} → {to}
              </span>
              <span>by {by}:</span>
              <span className="text-brand">{outcome}</span>
            </li>
          ))}
        </ul>
      </div>
      <figcaption className="border-t border-border px-4 py-3 text-sm text-pretty text-muted-foreground">
        Handing an item on wakes the next owner: a bot gets a task, a person a
        desktop notification.
      </figcaption>
    </figure>
  );
}
