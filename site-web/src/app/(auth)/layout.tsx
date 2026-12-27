import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

/**
 * The sign-in shell: one centred column at every width, the brand over
 * the form. The card's top is held at a fifth of the screen's height, so
 * the form does not move as what the card holds changes. Each route puts
 * its legal links under the card.
 */
export default function AuthLayout({
  children,
}: Readonly<{ children: React.ReactNode }>) {
  return (
    <main className="flex flex-1 flex-col items-center gap-8 px-4 pt-[max(2.5rem,calc(20vh-4rem))] pb-10">
      <BrandMark linkComponent={Link} className="text-[1.75rem]" />
      {children}
    </main>
  );
}
