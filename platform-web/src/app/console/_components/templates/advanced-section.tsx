import { ChevronRight } from "lucide-react";

/** One part of the advanced section, under its own heading. */
export type AdvancedPart = {
  id: string;
  title: string;
  content: React.ReactNode;
};

/**
 * What a settings page holds for the few who need it, folded into one
 * section below the ones everybody uses (ADR-0354). It opens on its
 * heading and keeps each part under a heading of its own; a part's
 * fragment opens it, so a link to one still lands on it.
 */
export function AdvancedSection({
  title,
  parts,
}: {
  title: string;
  parts: readonly AdvancedPart[];
}) {
  if (parts.length === 0) return null;
  return (
    <details
      id="advanced"
      className="group scroll-mt-16 rounded-xl border bg-card"
    >
      <summary className="flex cursor-pointer list-none items-center gap-2 rounded-xl px-4 py-3 outline-none select-none transition-colors hover:bg-muted/50 focus-visible:ring-3 focus-visible:ring-ring/50 [&::-webkit-details-marker]:hidden">
        <ChevronRight
          aria-hidden
          className="size-4 text-muted-foreground transition-transform duration-200 group-open:rotate-90"
        />
        <h2 className="text-base">{title}</h2>
      </summary>
      <div className="flex flex-col divide-y border-t">
        {parts.map((part) => (
          <section
            key={part.id}
            id={part.id}
            aria-labelledby={`${part.id}-title`}
            className="flex flex-col gap-3 p-4"
          >
            <h3 id={`${part.id}-title`} className="font-medium">
              {part.title}
            </h3>
            {part.content}
          </section>
        ))}
      </div>
    </details>
  );
}
