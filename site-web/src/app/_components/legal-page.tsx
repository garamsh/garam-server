import Link from "next/link";

/** The other language's version of the same page. */
type Other = { href: string; label: string; lang: "en" | "ko" };

/**
 * A public page of plain sections: the privacy page and the terms, in
 * English at `/<page>` and Korean at `/<page>/ko`. It is static, as
 * `/abuse` is, and links to its other language and the home page.
 */
export function LegalPage({
  lang,
  title,
  other,
  home,
  children,
}: {
  lang: "en" | "ko";
  title: string;
  other: Other;
  home: string;
  children: React.ReactNode;
}) {
  return (
    <main
      lang={lang}
      className="mx-auto flex w-full max-w-prose flex-1 flex-col gap-8 px-6 py-14"
    >
      <div className="flex items-baseline justify-between gap-4">
        <h1 className="font-heading text-2xl font-semibold">{title}</h1>
        <Link
          className="text-sm text-muted-foreground underline"
          href={other.href}
          hrefLang={other.lang}
          lang={other.lang}
        >
          {other.label}
        </Link>
      </div>
      {children}
      <p>
        <Link className="underline" href="/">
          {home}
        </Link>
      </p>
    </main>
  );
}

/** One titled part of a legal page. */
export function Part({
  title,
  children,
}: {
  title: string;
  children: React.ReactNode;
}) {
  return (
    <section className="flex flex-col gap-3">
      <h2 className="text-lg font-semibold">{title}</h2>
      {children}
    </section>
  );
}

/** What a cookie is for and how long it stays, one row each. */
export function CookieTable({
  head,
  rows,
}: {
  head: [string, string, string];
  rows: [string, string, string][];
}) {
  return (
    <table className="w-full text-left text-sm">
      <thead className="text-muted-foreground">
        <tr>
          {head.map((cell) => (
            <th key={cell} scope="col" className="py-1.5 pr-4 font-medium">
              {cell}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map(([name, what, kept]) => (
          <tr key={name} className="border-t align-top">
            <td className="py-1.5 pr-4 font-mono">{name}</td>
            <td className="py-1.5 pr-4">{what}</td>
            <td className="py-1.5">{kept}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}
