"use client";

import { useEffect, useRef, useState } from "react";

import { DownloadButton } from "../download-button";
import { AppWindow } from "./app-window";
import type { Words } from "./words";

// The pinned screen's scroll is cut into beats, each the moment `t` of the
// sample work that begins there; before `LEAD` the first screen stands.
const SCROLL = 5.2;
const LEAD = 0.6;
const BEATS = [
  0, 0.12, 0.42, 0.74, 1, 1.08, 1.5, 2, 2.05, 2.3, 2.72, 3, 3.05, 3.3, 3.6,
];
const STARTS = [0, ...BEATS.map((t) => (LEAD + t) / SCROLL), 1];
// The moment each step's own picture is drawn at where the steps are
// stacked.
const STILLS = [0.95, 1.95, 2.6, 3.95];

/**
 * The beat the pinned screen is at, or -1 before the work begins. A
 * sentinel spans each beat's stretch of the scroll, and the observer's
 * root is the top edge of the window, so the scroll itself is never read
 * or changed.
 */
function useBeat() {
  const track = useRef<HTMLDivElement>(null);
  const [beat, setBeat] = useState(-1);
  useEffect(() => {
    const sentinels = Array.from(track.current?.children ?? []);
    const here = new Set<number>();
    const watch = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          const index = sentinels.indexOf(entry.target);
          if (entry.isIntersecting) here.add(index);
          else here.delete(index);
        }
        if (here.size > 0) setBeat(Math.max(...here) - 1);
      },
      { rootMargin: "0px 0px -99.8% 0px" },
    );
    for (const sentinel of sentinels) watch.observe(sentinel);
    return () => watch.disconnect();
  }, []);
  return { track, beat };
}

function DownloadAction({ words, href }: { words: Words; href: string }) {
  return (
    <div className="go">
      <DownloadButton
        href={href}
        label={words.download}
        className="max-[1000px]:w-full"
      />
      <span>{words.platform}</span>
    </div>
  );
}

/**
 * The first screen and the four steps (ADR-0454). Where the window is wide
 * and motion is welcome the app stays in place and only the step shown
 * changes; anywhere else, and with scripts off, the same words stand one
 * under the other, each with the app at that step. The words are in the
 * page once; CSS decides which of the two it is.
 */
export function LandingTour({ words, href }: { words: Words; href: string }) {
  const { track, beat } = useBeat();
  // Before the work begins the finished screen stands whole.
  const t = beat < 0 ? 3.95 : BEATS[beat];
  const step = beat < 0 ? -1 : Math.min(3, Math.floor(t));
  const view =
    step < 0 ? "h" : t < 0.42 ? "0" : String(step === 0 ? 1 : step + 1);
  return (
    <section className="tour">
      <div className="track" ref={track} aria-hidden="true">
        {STARTS.slice(0, -1).map((start, index) => (
          <div
            key={start}
            style={
              {
                "--from": start,
                "--to": STARTS[index + 1],
              } as React.CSSProperties
            }
          />
        ))}
      </div>
      <div className="pinned">
        <div className="captions">
          <div className={`hero${step < 0 ? " on" : ""}`}>
            <h1>{words.pitch}</h1>
            <p className="sub">{words.sub}</p>
            <DownloadAction words={words} href={href} />
          </div>
          <p className="sr-only">{words.screen}</p>
          {words.steps.map((s, index) => (
            <section
              key={s.title}
              className={`step${step === index ? " on" : ""}`}
            >
              <h2>{s.title}</h2>
              <p>{s.body}</p>
              <div className={`still s${index + 1}`}>
                <div className="box">
                  <AppWindow words={words.app} t={STILLS[index]} />
                </div>
              </div>
            </section>
          ))}
        </div>
        <div className="stage" data-view={view}>
          <div className="lens">
            <div className="box">
              <AppWindow words={words.app} t={t} />
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
