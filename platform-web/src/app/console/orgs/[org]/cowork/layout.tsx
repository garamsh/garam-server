import { Suspense } from "react";

import { ShellCoworkRead } from "../../../_components/cowork/shell-cowork-read";

/**
 * Everything inside one organization's Cowork. Its only work is reading
 * what the list column shows of it, behind `<Suspense>` so that no page
 * below waits on it: the page's reads start beside these, not after
 * them (stack-nextjs.md §Server Components — pages and layouts).
 */
export default function CoworkLayout({
  children,
  params,
}: Readonly<{
  children: React.ReactNode;
  params: Promise<{ org: string }>;
}>) {
  return (
    <>
      {children}
      <Suspense fallback={null}>
        <ShellCoworkRead org={params.then((resolved) => resolved.org)} />
      </Suspense>
    </>
  );
}
