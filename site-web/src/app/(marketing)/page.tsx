import { ArrowDownToLine } from "lucide-react";
import type { Metadata } from "next";
import { getImageProps } from "next/image";
import Link from "next/link";

import { Button } from "@garam/design/ui/button";

import { languageAddress, type Locale } from "@/lib/locale";
import { readAddressLocale, readLocale } from "@/lib/locale-server";
import { pageMetadata } from "@/lib/page-metadata";
import { PITCH } from "@/lib/pitch";

/**
 * What the landing page says, in the visitor's language (ADR-0361): the
 * one sentence, its one action, and the app shot whose own text is in
 * the same language.
 */
const WORDS: Record<
  Locale,
  {
    pitch: string;
    download: string;
    shot: string;
    shotDark: string;
    alt: string;
  }
> = {
  en: {
    pitch: PITCH.en,
    download: "Download",
    shot: "/landing/desktop-chat-en.webp",
    shotDark: "/landing/desktop-chat-en-dark.webp",
    alt: "The garam desktop app: an organization's chats with its four bots, and a bot answering a review it was asked for.",
  },
  ko: {
    pitch: PITCH.ko,
    download: "내려받기",
    shot: "/landing/desktop-chat-ko.webp",
    shotDark: "/landing/desktop-chat-ko-dark.webp",
    alt: "garam 데스크톱 앱: 한 조직의 봇 넷과 나눈 채팅, 그리고 부탁받은 리뷰에 답하는 봇.",
  },
};

/** Head metadata in the visitor's language; Next.js reads it by name. */
export async function generateMetadata(): Promise<Metadata> {
  const locale = await readLocale();
  return pageMetadata({
    path: languageAddress("/", await readAddressLocale()),
    locale,
    title: "garam",
    description: PITCH[locale],
  });
}

/** The sentence's entrance where motion is welcome: short, and over
 *  before a reader reaches for the button, which never waits on it. */
const RISE =
  "motion-safe:animate-in motion-safe:fade-in motion-safe:slide-in-from-bottom-2 motion-safe:duration-300 motion-safe:ease-out";

/**
 * The public front door: one sentence and one action, then the desktop
 * app itself (mockup S1-1, ADR-0358). A first-time visitor starts by
 * installing the desktop app, which is where a bot is made, so Download
 * is the only button and is there from the first frame; signing in
 * stays in the header. The surface is plain and the button is filled
 * without colour (ADR-0361), so the bots' faces in the shot are the
 * colour the page shows.
 */
export default async function LandingPage() {
  const [locale, address] = await Promise.all([
    readLocale(),
    readAddressLocale(),
  ]);
  const words = WORDS[locale];
  // The shot in the system's light or dark, as a <picture>: the browser
  // fetches the one source it shows, at the width the layout needs.
  const shot = {
    width: 3200,
    height: 2000,
    alt: words.alt,
    sizes: "(min-width: 80rem) 72rem, calc(100vw - 3rem)",
    fetchPriority: "high",
    loading: "eager",
  } as const;
  const dark = getImageProps({ ...shot, src: words.shotDark }).props;
  const { props: light } = getImageProps({ ...shot, src: words.shot });
  return (
    <section className="mx-auto flex w-full max-w-shell flex-col items-center gap-10 px-6 pt-18 pb-20 text-center max-sm:pt-14">
      <h1
        className={`max-w-[18em] font-heading text-[clamp(2.25rem,1.4rem+3.4vw,4rem)] leading-[1.08] font-semibold tracking-[-0.03em] text-balance break-keep ${RISE}`}
      >
        {words.pitch}
      </h1>
      <Button asChild size="lg" className="h-12 gap-2 px-6 text-base">
        <Link href={languageAddress("/download", address)}>
          <ArrowDownToLine aria-hidden className="size-5" />
          {words.download}
        </Link>
      </Button>
      <picture className="mt-2 block w-full max-w-6xl">
        <source
          media="(prefers-color-scheme: dark)"
          srcSet={dark.srcSet}
          sizes={dark.sizes}
        />
        <img
          {...light}
          alt={words.alt}
          className="w-full rounded-xl border border-border shadow-[0_24px_48px_-16px_rgb(0_0_0/0.25)]"
        />
      </picture>
    </section>
  );
}
