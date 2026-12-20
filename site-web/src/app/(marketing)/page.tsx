import { ArrowDownToLine } from "lucide-react";
import type { Metadata } from "next";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";

/** The one sentence the landing page says, and its description. */
const PITCH = "Make bots on your PC and work together with them.";

export const metadata: Metadata = {
  description: PITCH,
};

/** The entrance each line of the hero rises in with, where motion is
 *  welcome; `backwards` holds a delayed line hidden until its turn. */
const RISE =
  "motion-safe:animate-in motion-safe:fade-in motion-safe:slide-in-from-bottom-4 motion-safe:duration-700 motion-safe:ease-out motion-safe:[animation-fill-mode:backwards]";

/**
 * The public front door: one sentence and one action, filling the first
 * screen. A first-time visitor starts by installing the desktop app,
 * which is where a bot is made, so Download is the only button; signing
 * in stays in the header.
 */
export default function LandingPage() {
  return (
    <section className="relative isolate flex min-h-[calc(100svh-3.75rem)] items-center overflow-hidden">
      {/* The ruled plane faded out from the centre, and a soft glow of
          the brand colour behind the sentence. */}
      <div
        aria-hidden
        className="ruled-plane pointer-events-none absolute inset-0 -z-10 [mask-image:radial-gradient(ellipse_70%_60%_at_50%_45%,black,transparent)]!"
      />
      <div
        aria-hidden
        className="pointer-events-none absolute top-1/2 left-1/2 -z-10 h-[28rem] w-[min(56rem,90vw)] -translate-x-1/2 -translate-y-1/2 rounded-full bg-brand/15 blur-3xl"
      />
      <div className="mx-auto flex w-full max-w-shell flex-col items-center gap-10 px-6 py-20 text-center">
        <h1
          className={`max-w-5xl font-heading text-[clamp(2.5rem,1.4rem+4.2vw,4.75rem)] leading-[1.02] font-semibold tracking-[-0.045em] text-balance ${RISE}`}
        >
          {PITCH}
        </h1>
        <Button
          asChild
          size="lg"
          className={`h-12 gap-2 rounded-full px-7 text-base shadow-lg shadow-primary/25 transition-[transform,box-shadow,background-color] hover:-translate-y-0.5 hover:shadow-xl hover:shadow-primary/30 active:translate-y-0 active:scale-[0.98] motion-safe:[animation-delay:150ms] ${RISE}`}
        >
          <Link href="/download">
            <ArrowDownToLine aria-hidden className="size-5" />
            Download
          </Link>
        </Button>
      </div>
    </section>
  );
}
