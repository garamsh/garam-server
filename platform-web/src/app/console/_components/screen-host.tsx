"use client";

import {
  createContext,
  useContext,
  useId,
  useLayoutEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";

import { useHydrated } from "@/hooks/use-hydrated";

type Host = {
  show: (owner: string, screen: ReactNode) => void;
  drop: (owner: string) => void;
};

const Hosting = createContext<Host | null>(null);

/**
 * The one place a segment's screen is drawn after a click. What was held
 * of it stands in the segment's loading shape and what the server answers
 * stands in its page, which React holds as two trees: drawn in either, the
 * second takes the first one's place with new elements, and whoever had
 * begun to write loses the box. Both hand the screen here instead
 * (`Hosted`), where the second is the first one updated.
 */
export function ScreenHost({ children }: { children: ReactNode }) {
  const [shown, setShown] = useState<{ owner: string; screen: ReactNode }>();
  const host = useMemo<Host>(
    () => ({
      show: (owner, screen) => setShown({ owner, screen }),
      drop: (owner) =>
        setShown((now) => (now?.owner === owner ? undefined : now)),
    }),
    [],
  );
  return (
    <>
      {shown && <Hosting value={null}>{shown.screen}</Hosting>}
      <Hosting value={host}>{children}</Hosting>
    </>
  );
}

/**
 * A whole screen, drawn by the `ScreenHost` above it. The screen a
 * document arrives with is drawn where it is, as the server drew it, and
 * so is one with no host.
 */
export function Hosted({ children }: { children: ReactNode }) {
  const host = useContext(Hosting);
  // False only while the document is taken up, and never changed after,
  // which would move a screen on show.
  const [routed] = useState(useHydrated());
  const owner = useId();
  const up = routed ? host : null;
  // Before the paint, so what was held shows as soon as it is pressed.
  useLayoutEffect(() => up?.show(owner, children), [up, owner, children]);
  useLayoutEffect(() => () => up?.drop(owner), [up, owner]);
  return up ? null : <Hosting value={null}>{children}</Hosting>;
}
