import { useId } from "react";

/** One row of the card a bot's overview says its facts in. */
export function OverviewRow({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  const id = useId();
  return (
    <section
      aria-labelledby={id}
      className="flex min-h-16 flex-col justify-center gap-0.5 py-2.5"
    >
      <h2 id={id} className="font-semibold">
        {title}
      </h2>
      <div className="text-[0.8125rem] text-muted-foreground wrap-anywhere">
        {children}
      </div>
    </section>
  );
}
