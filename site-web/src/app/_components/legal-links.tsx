import Link from "next/link";

/**
 * The privacy page and the terms, linked from every footer a visitor
 * signs in or downloads from (the landing's and the sign-in pages').
 */
export function LegalLinks({ className }: { className: string }) {
  return (
    <nav aria-label="Legal" className="flex gap-4">
      <Link href="/privacy" className={className}>
        Privacy
      </Link>
      <Link href="/terms" className={className}>
        Terms
      </Link>
    </nav>
  );
}
