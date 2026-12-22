"use client";

import Link, { useLinkStatus } from "next/link";
import { useState, type ComponentProps } from "react";

/**
 * Says, to the link around it, that its navigation is in flight: the
 * link styles itself as the selected one at once
 * (`has-data-[pending=true]:`), since a slow read would otherwise leave
 * the old page marked for the whole wait.
 */
function Pending() {
  const { pending } = useLinkStatus();
  return <span hidden data-pending={pending} />;
}

/**
 * Prefetches a console route whole on pointer, focus, or touch intent,
 * so a click shows the screen at once rather than a skeleton; the shell
 * then reads it again behind it (`RefreshBehind`, ADR-0358).
 */
export function IntentLink({
  onMouseEnter,
  onFocus,
  onTouchStart,
  children,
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
    >
      {children}
      <Pending />
    </Link>
  );
}
