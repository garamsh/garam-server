// The parts every screen before the chat is drawn with: the mark above
// and one card under it.

import type { ReactNode } from "react";

/** A button as wide as its card. */
export const BUTTON = "h-11 rounded-[10px] text-[15px] font-semibold";

/** An outlined button's edge on a card. */
export const OUTLINE = "border-foreground/18";

export const BIG = `${BUTTON} mt-6.5 w-full`;

export function Card({ children }: { children: ReactNode }) {
  return (
    <section className="mt-6.5 w-full max-w-[420px] rounded-[18px] border bg-card px-4.5 pt-7 pb-6.5 text-[15px] leading-[1.55] break-keep sm:px-7.5 sm:pt-7.5 sm:pb-7">
      {children}
    </section>
  );
}

export function Mark() {
  return (
    <svg viewBox="0 0 100 100" aria-hidden className="size-6.5">
      <path
        fill="currentColor"
        fillRule="evenodd"
        d="M4 0H96A4 4 0 0 1 100 4V96A4 4 0 0 1 96 100H4A4 4 0 0 1 0 96V4A4 4 0 0 1 4 0ZM17 15H45V29H17ZM45 15H59V85H45ZM17 71H45V85H17ZM59 43H87V57H59Z"
      />
    </svg>
  );
}
