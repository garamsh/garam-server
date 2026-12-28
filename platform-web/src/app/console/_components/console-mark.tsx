import { createLucideIcon } from "lucide-react";

/** The mark of the way into the garam console: a console window. */
export const ConsoleMark = createLucideIcon("console-mark", [
  [
    "rect",
    { width: "18", height: "16", x: "3", y: "4", rx: "2.5", key: "window" },
  ],
  ["path", { d: "M3 9.5h18M7.5 13.5h4M7.5 16.5h7", key: "lines" }],
]);

/** The garam mark, which names the console at the head of its menu. */
export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 100 100" aria-hidden className={className}>
      <path
        fill="currentColor"
        fillRule="evenodd"
        d="M4 0H96A4 4 0 0 1 100 4V96A4 4 0 0 1 96 100H4A4 4 0 0 1 0 96V4A4 4 0 0 1 4 0ZM17 15H45V29H17ZM45 15H59V85H45ZM17 71H45V85H17ZM59 43H87V57H59Z"
      />
    </svg>
  );
}
