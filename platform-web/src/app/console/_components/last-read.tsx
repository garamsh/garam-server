"use client";

import { useLayoutEffect, useState } from "react";

import { useHeldRead, type HeldAbout } from "@garam/design/hooks/use-held";

import { Hosted } from "./screen-host";

/**
 * What a screen drew for this address last, held as the teams and skills
 * hold theirs: in the tab's memory alone, under the signed-in person
 * (`held-account.tsx`), until a sign-out, another account or a loss of
 * access drops it. A read that failed is not held; one that was drawn
 * with `failure` and nothing before it shows what was held under that
 * line. A `whole` screen, the page's own and not a part of it, is drawn
 * by the segment's `ScreenHost`, as `LastRead` draws what was held.
 */
export function KeptScreen({
  about,
  whole = false,
  failed = false,
  failure,
  children,
}: {
  about: HeldAbout;
  whole?: boolean;
  /** Whether `children` says the screen was not read. */
  failed?: boolean;
  /** Said over what was held; without it nothing held is shown. */
  failure?: React.ReactNode;
  children: React.ReactNode;
}) {
  const [kept, keep] = useHeldRead<React.ReactNode>(about);
  // Only a screen that opened on the failed read draws what was held:
  // one already on show keeps itself (`KeepThread`).
  const [openedFailed] = useState(failed);
  useLayoutEffect(() => {
    if (!failed) keep(children);
  }, [failed, children, keep]);
  const over = failed && openedFailed && failure && kept;
  // The line's place is held where there is none, so that the screen
  // under it is the same one with it and without.
  const screen = (
    <>
      {over ? failure : null}
      {over ? kept : children}
    </>
  );
  return whole ? <Hosted>{screen}</Hosted> : screen;
}

/**
 * Draws what was held for `about` while the server is asked for the
 * screen, or `otherwise` where nothing is.
 */
export function LastRead({
  about,
  otherwise,
}: {
  about: HeldAbout;
  otherwise: React.ReactNode;
}) {
  const [kept] = useHeldRead<React.ReactNode>(about);
  if (!kept) return otherwise;
  // Shaped as `KeptScreen` shapes it, which takes this one over.
  return (
    <Hosted>
      <>
        {null}
        {kept}
      </>
    </Hosted>
  );
}
