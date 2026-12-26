import type { ComponentProps } from "react";

/**
 * `next/link` for a test that holds when a link prefetches, which jsdom
 * shows nothing of: the anchor carries what the link was told.
 */
export default function Link({
  prefetch,
  href,
  children,
  ...props
}: Omit<ComponentProps<"a">, "href"> & {
  href: string;
  prefetch?: boolean;
}) {
  return (
    <a {...props} href={href} data-prefetch={String(prefetch ?? "seen")}>
      {children}
    </a>
  );
}

export const useLinkStatus = () => ({ pending: false });
