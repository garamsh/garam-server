import Link from "next/link";

import { BrandMark } from "@garam/design/components/brand-mark";

import { languageAddress, type Locale } from "@/lib/locale";

/** The brand, linking to the home page in the address's language: the
 *  kit's mark names `/` itself. */
export function HomeLink({
  address,
  className,
}: {
  address: Locale | null;
  className: string;
}) {
  const home = languageAddress("/", address);
  return (
    <BrandMark
      linkComponent={(props) => <Link {...props} href={home} />}
      className={className}
    />
  );
}
