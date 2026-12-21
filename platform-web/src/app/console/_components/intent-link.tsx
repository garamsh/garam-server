"use client";

import Link from "next/link";
import { useState, type ComponentProps } from "react";

/**
 * Prefetches a console route whole on pointer, focus, or touch intent,
 * so a click shows the screen at once rather than a skeleton; the shell
 * then reads it again behind it (`RefreshBehind`, ADR-0358).
 */
export function IntentLink({
  onMouseEnter,
  onFocus,
  onTouchStart,
  ...props
}: Omit<ComponentProps<typeof Link>, "prefetch">) {
  const [intent, setIntent] = useState(false);

  return (
    <Link
      {...props}
      prefetch={intent}
      onMouseEnter={(event) => {
        setIntent(true);
        onMouseEnter?.(event);
      }}
      onFocus={(event) => {
        setIntent(true);
        onFocus?.(event);
      }}
      onTouchStart={(event) => {
        setIntent(true);
        onTouchStart?.(event);
      }}
    />
  );
}
