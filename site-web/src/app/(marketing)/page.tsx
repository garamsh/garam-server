import { ArrowDownToLine } from "lucide-react";
import type { Metadata } from "next";
import Image from "next/image";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";

/** The one sentence the landing page says, and its description. */
const PITCH = "Make bots on your PC and work together with them.";

export const metadata: Metadata = {
  description: PITCH,
};

/** The sentence's entrance where motion is welcome: short, and over
 *  before a reader reaches for the button, which never waits on it. */
const RISE =
  "motion-safe:animate-in motion-safe:fade-in motion-safe:slide-in-from-bottom-2 motion-safe:duration-300 motion-safe:ease-out";

/**
 * The public front door: one sentence and one action, then the desktop
 * app itself (mockup S1-1, ADR-0358). A first-time visitor starts by
 * installing the desktop app, which is where a bot is made, so Download
 * is the only button and is there from the first frame; signing in
 * stays in the header.
 */
export default function LandingPage() {
  return (
    <section className="relative isolate overflow-hidden">
      {/* The ruled plane faded out from the centre, and a soft glow of
          the brand colour behind the sentence. */}
      <div
        aria-hidden
        className="ruled-plane pointer-events-none absolute inset-0 -z-10 [mask-image:radial-gradient(ellipse_70%_60%_at_50%_45%,black,transparent)]!"
      />
      <div
        aria-hidden
        className="pointer-events-none absolute top-[22rem] left-1/2 -z-10 h-[28rem] w-[min(56rem,90vw)] -translate-x-1/2 -translate-y-1/2 rounded-full bg-brand/15 blur-3xl"
      />
      <div className="mx-auto flex w-full max-w-shell flex-col items-center gap-10 px-6 pt-24 pb-20 text-center max-sm:pt-16">
        <h1
          className={`max-w-5xl font-heading text-[clamp(2.5rem,1.4rem+4.2vw,4.75rem)] leading-[1.02] font-semibold tracking-[-0.045em] text-balance ${RISE}`}
        >
          {PITCH}
        </h1>
        <Button
          asChild
          size="lg"
          className="h-12 gap-2 rounded-full px-7 text-base shadow-lg shadow-primary/25 transition-[transform,box-shadow,background-color] hover:-translate-y-0.5 hover:shadow-xl hover:shadow-primary/30 active:translate-y-0 active:scale-[0.98]"
        >
          <Link href="/download">
            <ArrowDownToLine aria-hidden className="size-5" />
            Download
          </Link>
        </Button>
        <Image
          src="/landing/desktop-cowork.webp"
          width={1600}
          height={1000}
          priority
          sizes="(min-width: 80rem) 72rem, 92vw"
          alt="The garam desktop app on an organization's Cowork: the caller's schedule and to-dos over the drawers, pages, to-dos and meetings it holds."
          className="mt-6 w-full max-w-6xl rounded-xl border border-border/60 shadow-2xl shadow-black/40"
        />
      </div>
    </section>
  );
}
